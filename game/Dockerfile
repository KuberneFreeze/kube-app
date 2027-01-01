# syntax=docker/dockerfile:1.12
# Pod Invaders: one static binary, used by the game servers and by the targets.
ARG GO_IMAGE=golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
ARG BASE_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=0.0.0
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /pod-invaders .

FROM ${BASE_IMAGE}
ARG VERSION=0.0.0
ARG REVISION=unknown
LABEL org.opencontainers.image.title="pod-invaders" \
      org.opencontainers.image.source="https://github.com/KuberneFreeze/kube-app" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
COPY --from=build /pod-invaders /pod-invaders
USER 10001:10001
EXPOSE 8080 8081 9090
ENTRYPOINT ["/pod-invaders"]
CMD ["serve"]
