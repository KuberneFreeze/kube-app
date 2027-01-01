package game

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"rsc.io/qr"
)

const (
	closeBadCode websocket.StatusCode = 4001
	closeFull    websocket.StatusCode = 4002

	maxMessagesPerSecond = 80
)

type Handlers struct {
	hub       *Hub
	files     fs.FS
	publicURL string
}

func NewHandlers(hub *Hub, files fs.FS, publicURL string) *Handlers {
	return &Handlers{hub: hub, files: files, publicURL: strings.TrimSuffix(publicURL, "/")}
}

// Player serves the phones. Public: the code of the QR code is the only key.
func (s *Handlers) Player() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page("player.html"))
	mux.Handle("GET /assets/", cached(http.FileServerFS(s.files)))
	mux.HandleFunc("GET /ws", s.playerSocket)
	return secured(mux)
}

// Screen serves the big screen and its buttons. In the cluster, Traefik only
// lets the k8s-admins group reach this port.
func (s *Handlers) Screen() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /screen", s.page("screen.html"))
	mux.Handle("GET /assets/", cached(http.FileServerFS(s.files)))
	mux.HandleFunc("GET /screen/ws", s.screenSocket)
	mux.HandleFunc("GET /screen/qr.png", s.qrCode)
	return secured(mux)
}

func (s *Handlers) Internal() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	// Ready once the pods are known. Liveness never depends on Valkey.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ready := make(chan bool, 1)
		s.hub.do(func() { ready <- s.hub.synced && s.hub.shared.Code != "" })
		select {
		case ok := <-ready:
			if ok {
				w.WriteHeader(http.StatusOK)
				return
			}
		case <-s.hub.ending:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	return mux
}

func (s *Handlers) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		data, err := fs.ReadFile(s.files, name)
		if err != nil {
			http.Error(w, "page missing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}
}

// cached is short on purpose: the assets have no version in their name.
func cached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		next.ServeHTTP(w, r)
	})
}

func secured(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer") // the code is in the URL
		next.ServeHTTP(w, r)
	})
}

func (s *Handlers) qrCode(w http.ResponseWriter, r *http.Request) {
	code := s.currentCode(r.Context())
	image, err := qr.Encode(s.publicURL+"/?c="+code, qr.M)
	if err != nil || code == "" {
		http.Error(w, "no code yet", http.StatusServiceUnavailable)
		return
	}
	image.Scale = 12
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(image.PNG())
}

func (s *Handlers) currentCode(ctx context.Context) string {
	code := make(chan string, 1)
	s.hub.do(func() { code <- s.hub.shared.Code })
	select {
	case value := <-code:
		return value
	case <-ctx.Done():
	case <-s.hub.ending:
	}
	return ""
}

func (s *Handlers) playerSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil) // refuses other origins
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	query := r.URL.Query()
	code := s.currentCode(r.Context())
	if code == "" || !strings.EqualFold(strings.TrimSpace(query.Get("c")), code) {
		time.Sleep(500 * time.Millisecond) // slows down guessing
		_ = conn.Close(closeBadCode, "wrong code")
		return
	}
	token := query.Get("k")
	if len(token) < 16 || len(token) > 64 {
		token = randomCode(24)
	}
	s.serve(r.Context(), conn, s.hub.join(token, false), func(c *client, data []byte) {
		var message struct {
			X    *float64 `json:"x"`
			Fire *bool    `json:"f"`
		}
		if json.Unmarshal(data, &message) == nil {
			s.hub.input(c, message.X, message.Fire)
		}
	})
}

func (s *Handlers) screenSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	s.serve(r.Context(), conn, s.hub.join("", true), func(_ *client, data []byte) {
		var message struct {
			Command string `json:"c"`
			Value   int    `json:"n"`
		}
		if json.Unmarshal(data, &message) == nil {
			s.hub.command(message.Command, message.Value)
		}
	})
}

func (s *Handlers) serve(ctx context.Context, conn *websocket.Conn, c *client, receive func(*client, []byte)) {
	if c == nil {
		_ = conn.Close(closeFull, "server full")
		return
	}
	defer s.hub.leave(c)
	conn.SetReadLimit(512)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		defer cancel()
		for data := range c.out {
			writeCtx, done := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, data)
			done()
			if err != nil {
				return
			}
		}
		// The hub closed the queue: the server stops, or the browser is too slow.
		_ = conn.Close(websocket.StatusGoingAway, "reconnect")
	}()

	windowStart, count := time.Now(), 0
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if time.Since(windowStart) > time.Second {
			windowStart, count = time.Now(), 0
		}
		if count++; count > maxMessagesPerSecond {
			_ = conn.Close(websocket.StatusPolicyViolation, "too many messages")
			return
		}
		receive(c, data)
	}
}
