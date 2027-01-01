package game

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	server := miniredis.RunT(t)
	store, err := NewStore(t.Context(), server.Addr())
	if err != nil {
		t.Fatal(err)
	}
	go func() { // miniredis never expires a key by itself
		for t.Context().Err() == nil {
			time.Sleep(50 * time.Millisecond)
			server.FastForward(50 * time.Millisecond)
		}
	}()
	t.Cleanup(store.Close)
	return store
}

func waitFor(t *testing.T, what string, timeout time.Duration, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestSlotsAreStableAndReused(t *testing.T) {
	store, ctx := newTestStore(t), t.Context()
	slots, err := store.Slots(ctx, []string{"a", "b", "c"}, nil)
	if err != nil || slots["a"] != 0 || slots["b"] != 1 || slots["c"] != 2 {
		t.Fatalf("slots %v, error %v", slots, err)
	}
	// "b" is deleted, its replacement takes the same place.
	slots, err = store.Slots(ctx, []string{"c", "d", "a"}, []string{"b"})
	if err != nil || slots["a"] != 0 || slots["d"] != 1 || slots["c"] != 2 {
		t.Fatalf("slots %v, error %v", slots, err)
	}
}

func TestKillsAreSpacedOut(t *testing.T) {
	store, ctx := newTestStore(t), t.Context()
	for range 3 {
		if err := store.QueueKill(ctx, kill{UID: "u"}); err != nil {
			t.Fatal(err)
		}
	}
	allowed := 0
	for range 10 {
		k, err := store.NextKill(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if k != nil {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("%d deletions at once, want 1", allowed)
	}
}

func TestKubeFleet(t *testing.T) {
	labels := map[string]string{"app.kubernetes.io/name": "pod-invaders", "app.kubernetes.io/component": "target"}
	pod := func(namespace, name string, labels map[string]string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, UID: "uid-1", Labels: labels},
			Spec:       corev1.PodSpec{NodeName: "kube-2"},
			Status:     corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
		}
	}
	client := fake.NewClientset(pod("arena", "invader-1", labels), pod("arena", "stranger", nil), pod("app", "kube-app", labels))
	fleet := &KubeFleet{client: client, namespace: "arena"}
	lists := make(chan []Pod, 10)
	go func() { _ = fleet.Run(t.Context(), func(pods []Pod) { lists <- pods }) }()

	if pods := <-lists; len(pods) != 1 || pods[0].Name != "invader-1" || pods[0].Node != "kube-2" || !pods[0].Ready {
		t.Fatalf("unexpected pods %+v", pods)
	}
	if err := fleet.Delete(t.Context(), "uid-1", "invader-1"); err != nil {
		t.Fatal(err)
	}
	if err := fleet.Delete(t.Context(), "uid-1", "invader-1"); err != nil {
		t.Fatalf("deleting a pod already gone: %v", err)
	}
	waitFor(t, "the pod leaves the list", 5*time.Second, func() bool { return len(<-lists) == 0 })
}

func TestPodsBeingDeletedAreHidden(t *testing.T) {
	now := metav1.Now()
	pods := alivePods([]*corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Name: "old", DeletionTimestamp: &now}}, {ObjectMeta: metav1.ObjectMeta{Name: "new"}}})
	if len(pods) != 1 || pods[0].Name != "new" || pods[0].Ready {
		t.Fatalf("unexpected pods %+v", pods)
	}
}

type testServer struct {
	hub     *Hub
	player  *httptest.Server
	screen  *httptest.Server
	stop    context.CancelFunc
	stopped chan struct{}
}

func startServer(t *testing.T, store *Store, fleet Fleet, name string) *testServer {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	hub := NewHub(store, fleet, ServerInfo{Name: name, Node: "kube-1"})
	handlers := NewHandlers(hub, fstest.MapFS{"player.html": {Data: []byte("<p>")}, "screen.html": {Data: []byte("<p>")}}, "http://game.test")
	s := &testServer{hub: hub, player: httptest.NewServer(handlers.Player()), screen: httptest.NewServer(handlers.Screen()), stop: stop, stopped: make(chan struct{})}
	go func() {
		defer close(s.stopped)
		if err := hub.Run(ctx); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		stop()
		<-s.stopped
		s.player.Close()
		s.screen.Close()
	})
	internal := handlers.Internal()
	waitFor(t, "server ready", 5*time.Second, func() bool {
		response := httptest.NewRecorder()
		internal.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		return response.Code == http.StatusOK
	})
	return s
}

func dial(t *testing.T, server *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), strings.Replace(server.URL, "http", "ws", 1)+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(1 << 20)
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func send(t *testing.T, conn *websocket.Conn, message string) {
	t.Helper()
	if err := conn.Write(t.Context(), websocket.MessageText, []byte(message)); err != nil {
		t.Fatal(err)
	}
}

func TestWrongCodeIsRefused(t *testing.T) {
	s := startServer(t, newTestStore(t), NewFakeFleet(12), "one")
	conn := dial(t, s.player, "/ws?c=WRONG")
	if _, _, err := conn.Read(t.Context()); websocket.CloseStatus(err) != closeBadCode {
		t.Fatalf("got %v, want close code %d", err, closeBadCode)
	}
}

func TestPublicPortHasNoBigScreen(t *testing.T) {
	s := startServer(t, newTestStore(t), NewFakeFleet(12), "one")
	for _, path := range []string{"/screen", "/screen/ws", "/screen/qr.png", "/metrics"} {
		response, err := http.Get(s.player.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s answers %d on the public port", path, response.StatusCode)
		}
	}
}

// A full game on two servers: nothing dies before the start, then the bots and
// a player destroy pods, which come back.
func TestGameOnTwoServers(t *testing.T) {
	store, fleet := newTestStore(t), NewFakeFleet(12)
	one := startServer(t, store, fleet, "one")
	two := startServer(t, store, &followFleet{fleet}, "two")
	code, err := store.Code(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	screen := dial(t, one.screen, "/screen/ws")
	player := dial(t, two.player, "/ws?k=0123456789abcdef&c="+code)
	var kills, births atomic.Int64
	go func() {
		for {
			_, data, err := screen.Read(t.Context())
			if err != nil {
				return
			}
			var message struct {
				M string `json:"m"`
				E Event  `json:"e"`
			}
			if json.Unmarshal(data, &message) != nil || message.M != "ev" {
				continue
			}
			switch message.E.Kind {
			case "kill":
				kills.Add(1)
			case "born":
				births.Add(1)
				// A fake pod takes 1.8 s to start, however many are destroyed.
				if ms := message.E.Ms; ms < 1700 || ms > 2800 {
					t.Errorf("replacement measured at %d ms, want about 1800", ms)
				}
			}
		}
	}()
	go func() {
		for {
			_, data, err := player.Read(t.Context())
			if err != nil {
				return
			}
			if strings.Contains(string(data), `"code"`) {
				t.Error("the code was sent to a player")
			}
		}
	}()

	send(t, player, `{"f":true}`)
	time.Sleep(time.Second)
	if n := len(one.hub.calls); kills.Load() != 0 || n == cap(one.hub.calls) {
		t.Fatalf("%d pods deleted before the start", kills.Load())
	}

	send(t, screen, `{"c":"bots","n":10}`)
	send(t, screen, `{"c":"start","n":20}`)
	waitFor(t, "pods are destroyed and replaced", 15*time.Second, func() bool { return kills.Load() >= 3 && births.Load() >= 2 })
	waitFor(t, "the player scores", 15*time.Second, func() bool {
		round, err := store.Read(t.Context(), time.Now().UnixMilli())
		return err == nil && len(round.Board) == 1 && round.Board[0].ID == PlayerID("0123456789abcdef") && round.Board[0].Score > 0
	})
	shared, err := store.Read(t.Context(), time.Now().UnixMilli())
	if err != nil || len(shared.Servers) != 2 || shared.Servers[0].Players+shared.Servers[1].Players != 11 {
		t.Fatalf("servers %+v, error %v", shared.Servers, err)
	}

	// The second server stops: its player is told to reconnect, its bots move.
	two.stop()
	<-two.stopped
	waitFor(t, "the bots move to the other server", 5*time.Second, func() bool {
		shared, err := store.Read(t.Context(), time.Now().UnixMilli())
		return err == nil && len(shared.Servers) == 1 && shared.Servers[0].Players == 10
	})
}

// followFleet lets a second server watch the same fake pods.
type followFleet struct{ *FakeFleet }

func (f *followFleet) Run(ctx context.Context, onChange func([]Pod)) error {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		f.mu.Lock()
		pods := append([]Pod(nil), f.pods...)
		f.mu.Unlock()
		onChange(pods)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
