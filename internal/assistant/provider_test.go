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
	p := newChatProvider()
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

func TestRouterTransport(t *testing.T) {
	p := newChatProvider()
	config := Settings{Mode: ExternalReview, ProfileID: RouterProfile}
	calls := 0
	status := http.StatusOK
	p.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "openrouter.ai" || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Errorf("unexpected router destination or authorization")
		}
		var response string
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path != "/api/v1/models" || r.Body != nil {
				t.Error("probe included body or used wrong path")
			}
			response = `{"data":[{"id":"test/model"}]}`
		case http.MethodPost:
			body, err := io.ReadAll(r.Body)
			if r.URL.Path != "/api/v1/chat/completions" || r.GetBody != nil || err != nil || string(body) != `{"test":true}` {
				t.Error("unexpected generation request")
			}
			response = "data: [DONE]\n\n"
		}
		return &http.Response{StatusCode: status,
			Header: http.Header{"Location": {"https://example.invalid"}, "Retry-After": {"12"}},
			Body:   io.NopCloser(strings.NewReader(response)), Request: r}, nil
	})
	for _, mode := range []string{Off, LocalOnly, "unknown"} {
		disabled := config
		disabled.Mode = mode
		if _, err := p.probe(t.Context(), disabled, "synthetic"); !errors.Is(err, ErrPolicy) {
			t.Errorf("mode %s: %v", mode, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.probe(ctx, config, "synthetic"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if calls != 0 {
		t.Fatalf("blocked calls = %d", calls)
	}
	models, err := p.probe(t.Context(), config, "synthetic")
	if err != nil || len(models.Models) != 1 || models.Models[0] != "test/model" {
		t.Fatalf("probe: %+v %v", models, err)
	}
	for _, tc := range []struct {
		status int
		code   string
	}{{307, "PROVIDER_REDIRECT"}, {401, "PROVIDER_AUTH"}, {402, "PROVIDER_BALANCE"},
		{403, "PROVIDER_ACCESS"}, {429, "PROVIDER_RATE_LIMIT"}, {503, "PROVIDER_SERVER"}} {
		status = tc.status
		before := calls
		_, err := p.stream(t.Context(), preparedRequest{settings: config, body: []byte(`{"test":true}`), secret: "synthetic"}, func(string) error {
			t.Error("unexpected token")
			return nil
		})
		code, retry := ProviderIssue(err)
		if code != tc.code || calls != before+1 || (tc.status == 429 && retry != "12") {
			t.Errorf("%d: %s %s, %d attempt(s)", status, code, retry, calls-before)
		}
	}
	started := make(chan struct{})
	p.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel = context.WithCancel(t.Context())
	cancelled := make(chan error, 1)
	go func() {
		_, err := p.stream(ctx, preparedRequest{settings: config, secret: "synthetic"}, func(string) error { return nil })
		cancelled <- err
	}()
	<-started
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled stream: %v", err)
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
			finish, err := newChatProvider().stream(t.Context(), preparedRequest{settings: Settings{Mode: LocalOnly, BaseURL: server.URL + "/v1"}}, func(text string) error {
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
	p := newChatProvider()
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
			p := newChatProvider()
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
