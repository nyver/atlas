package assistant

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLocalTransport(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer synthetic" ||
			r.ContentLength != 0 {
			t.Errorf("unexpected probe method, path, headers or body")
		}
		http.Redirect(w, r, "/wrong", http.StatusFound)
	}))
	defer server.Close()
	t.Setenv("HTTP_PROXY", "http://192.0.2.1:8080")
	p := newLocalProvider()
	config := Settings{Mode: LocalOnly, BaseURL: server.URL + "/v1"}
	_, err := p.probe(t.Context(), config, "synthetic")
	var status *ProviderError
	if !errors.As(err, &status) || status.Status != 302 {
		t.Fatalf("redirect: %v", err)
	}
	config.Mode = Off
	if _, err := p.probe(t.Context(), config, ""); !errors.Is(err, ErrPolicy) {
		t.Fatalf("OFF: %v", err)
	}
	config.Mode = LocalOnly
	for _, invalid := range []string{"http://localhost:80/v1", "http://192.0.2.1:80/v1", "http://127.0.0.1:80/v1?x",
		"http://127.0.0.1:80/v1#", "http://127.0.0.1:80/v1/../v1", "http://127.0.0.1:80/%761", "http://user@127.0.0.1:80/v1"} {
		config.BaseURL = invalid
		if _, err := p.probe(t.Context(), config, ""); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: %v", invalid, err)
		}
	}
	if _, err := localEndpoint("http://[::1]:8080/v1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("requests = %d", calls.Load())
	}
}

func TestLocalStream(t *testing.T) {
	for _, test := range []struct {
		name, input, text, finish string
		err                       error
	}{
		{"split", ": comment\r\n\r\ndata: {\"choices\":[\r\ndata: {\"delta\":{\"content\":\"Привет 🌿\"}}]}\r\n\r\n" +
			"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hidden\",\"tool_calls\":[{}]}}]}\n\ndata: [DONE]\n\n",
			"Привет 🌿", "stop", nil},
		{"finish", "data: {\"choices\":[{\"delta\":{\"content\":\"part\"},\"finish_reason\":\"length\"}]}\n\n", "part", "length", nil},
		{"long", "data: {\"choices\":[{\"delta\":{\"content\":\"" + strings.Repeat("x", 9000) + "\"}}]}\n\ndata: [DONE]\n\n", strings.Repeat("x", 9000), "stop", nil},
		{"huge", "data: " + strings.Repeat("x", maxEvent+1), "", "", ErrStream},
		{"error", "data: {\"choices\":[{\"delta\":{\"content\":\"part\"}}]}\n\ndata: {\"error\":{\"message\":\"private\"}}\n\n", "part", "", ErrStream},
		{"eof", "data: {\"choices\":[{\"delta\":{\"content\":\"part\"}}]}\n\n", "part", "", ErrStream},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
					t.Error("unexpected generation route")
				}
				if test.name != "split" {
					fmt.Fprint(w, test.input)
					return
				}
				for i := range len(test.input) {
					fmt.Fprint(w, test.input[i:i+1])
					w.(http.Flusher).Flush()
				}
			}))
			defer server.Close()
			got := strings.Builder{}
			finish, err := newLocalProvider().stream(t.Context(), preparedRequest{settings: Settings{Mode: LocalOnly, BaseURL: server.URL + "/v1"}}, func(text string) error {
				got.WriteString(text)
				return nil
			})
			if !errors.Is(err, test.err) || got.String() != test.text || finish != test.finish {
				t.Fatalf("unexpected result: bytes=%d finish=%q err=%v", got.Len(), finish, err)
			}
		})
	}
}

func TestLocalTimeoutAndRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Retry-After", "17")
			w.WriteHeader(429)
			return
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	settings := Settings{Mode: LocalOnly, BaseURL: server.URL + "/v1"}
	p := newLocalProvider()
	p.first = 40 * time.Millisecond
	_, err := p.stream(t.Context(), preparedRequest{settings: settings}, func(string) error { return nil })
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("timeout: %v", err)
	}
	_, err = p.probe(context.Background(), settings, "")
	var status *ProviderError
	if !errors.As(err, &status) || status.Status != 429 || status.RetryAfter != "17" {
		t.Fatalf("rate limit: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestFirstTokenAndIdleDeadlines(t *testing.T) {
	for _, before := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			p := newLocalProvider()
			p.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if before {
					<-request.Context().Done()
					return nil, request.Context().Err()
				}
				reader, writer := io.Pipe()
				go func() {
					fmt.Fprint(writer, "data: {\"choices\":[{\"delta\":{\"content\":\"part\"}}]}\n\n")
					<-request.Context().Done()
					writer.CloseWithError(request.Context().Err())
				}()
				return &http.Response{StatusCode: 200, Body: reader}, nil
			})
			start := time.Now()
			_, err := p.stream(t.Context(), preparedRequest{settings: Settings{Mode: LocalOnly, BaseURL: defaultEndpoint}}, func(string) error { return nil })
			want := p.idle
			if before {
				want = p.first
			}
			if !errors.Is(err, ErrTimeout) || time.Since(start) != want {
				t.Fatalf("first=%t: elapsed=%v err=%v", before, time.Since(start), err)
			}
		})
	}
}
