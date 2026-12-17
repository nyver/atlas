package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"
)

var (
	ErrProvider = errors.New("model unavailable")
	ErrTimeout  = errors.New("model timed out")
	ErrStream   = errors.New("invalid or interrupted response stream")
)

const (
	maxEvent  = 1 << 20
	maxAnswer = 4 << 20
)

type ProviderError struct {
	Status     int
	RetryAfter string
}

func (*ProviderError) Error() string { return "model provider returned an HTTP error" }

type ModelList struct {
	Models []string `json:"models"`
}

type preparedRequest struct {
	settings Settings
	body     []byte
	secret   string
}

type provider interface {
	probe(context.Context, Settings, string) (ModelList, error)
	stream(context.Context, preparedRequest, func(string) error) (string, error)
}

type chatProvider struct {
	client             *http.Client
	first, idle, total time.Duration
}

func newChatProvider() *chatProvider {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true,
	}
	return &chatProvider{
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		first: 90 * time.Second, idle: 60 * time.Second, total: 10 * time.Minute,
	}
}

func (p *chatProvider) request(ctx context.Context, settings Settings, secret, method, suffix string, body []byte) (*http.Response, error) {
	if err := settings.permit(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, providerFailure(ctx, ErrProvider)
	}
	base := routerEndpoint
	if settings.ProfileID == RouterProfile {
		if settings.BaseURL != "" {
			return nil, ErrConfig
		}
		if secret == "" {
			return nil, &ProviderError{Status: http.StatusUnauthorized}
		}
	} else {
		var err error
		base, err = localEndpoint(settings.BaseURL)
		if err != nil {
			return nil, err
		}
	}
	var content io.Reader
	if len(body) != 0 {
		content = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+suffix, content)
	if err != nil {
		return nil, ErrProvider
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if method == http.MethodPost {
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
	}
	response, err := p.client.Do(req)
	if err != nil {
		return nil, providerFailure(ctx, ErrProvider)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, &ProviderError{Status: response.StatusCode, RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
	}
	return response, nil
}

func retryAfter(value string) string {
	if n, err := strconv.ParseUint(value, 10, 32); err == nil {
		return strconv.FormatUint(n, 10)
	}
	if date, err := http.ParseTime(value); err == nil {
		return date.UTC().Format(http.TimeFormat)
	}
	return ""
}

func (p *chatProvider) probe(ctx context.Context, settings Settings, secret string) (ModelList, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := p.request(ctx, settings, secret, http.MethodGet, "/models", nil)
	if err != nil {
		return ModelList{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxEvent+1))
	if err != nil || len(body) > maxEvent {
		return ModelList{}, providerFailure(ctx, ErrProvider)
	}
	var responseData struct {
		Data []struct{ ID string }
	}
	if json.Unmarshal(body, &responseData) != nil {
		return ModelList{}, ErrProvider
	}
	list := ModelList{Models: []string{}}
	seen := make(map[string]bool)
	for _, entry := range responseData.Data {
		if entry.ID != "" && validModel(entry.ID) && !seen[entry.ID] {
			list.Models = append(list.Models, entry.ID)
			seen[entry.ID] = true
			if len(list.Models) == 200 {
				break
			}
		}
	}
	return list, nil
}

type streamEvent struct {
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

func (p *chatProvider) stream(ctx context.Context, request preparedRequest, emit func(string) error) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, p.total)
	defer cancel()
	ctx, timeout := context.WithCancelCause(ctx)
	defer timeout(nil)
	timer := time.AfterFunc(p.first, func() { timeout(ErrTimeout) })
	defer timer.Stop()
	response, err := p.request(ctx, request.settings, request.secret, http.MethodPost, "/chat/completions", request.body)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	var data bytes.Buffer
	size, used := 0, 0
	for {
		line, readErr := reader.ReadSlice('\n')
		size += len(line)
		if size > maxEvent {
			return "", ErrStream
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			// A single long data field can span several buffered reads.
			firstSize := len(line)
			line, readErr = longLine(reader, line, maxEvent-size)
			size += len(line) - firstSize
		}
		if readErr != nil {
			return "", providerFailure(ctx, ErrStream)
		}
		line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		if len(line) != 0 {
			if field, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				field = bytes.TrimPrefix(field, []byte(" "))
				data.Write(field)
				data.WriteByte('\n')
			}
			continue
		}
		size = 0
		if data.Len() == 0 {
			continue
		}
		payload := bytes.TrimSpace(data.Bytes())
		if bytes.Equal(payload, []byte("[DONE]")) {
			return "stop", nil
		}
		var event streamEvent
		if !utf8.Valid(payload) || json.Unmarshal(payload, &event) != nil ||
			(len(event.Error) != 0 && string(event.Error) != "null") {
			return "", ErrStream
		}
		data.Reset()
		for _, choice := range event.Choices {
			if choice.Index != 0 {
				continue
			}
			if content := choice.Delta.Content; content != "" &&
				(choice.Delta.Role == "" || choice.Delta.Role == "assistant") {
				used += len(content)
				if used > maxAnswer {
					return "limit", nil
				}
				if !timer.Stop() || ctx.Err() != nil {
					return "", providerFailure(ctx, ErrTimeout)
				}
				timer.Reset(p.idle)
				if err := emit(content); err != nil {
					return "", err
				}
			}
			if choice.FinishReason != "" {
				// Servers may signal completion without a separate [DONE] event.
				switch choice.FinishReason {
				case "stop", "length", "content_filter", "tool_calls", "function_call":
					return choice.FinishReason, nil
				default:
					return "other", nil
				}
			}
		}
	}
}

func longLine(reader *bufio.Reader, first []byte, remaining int) ([]byte, error) {
	line := append([]byte(nil), first...)
	for {
		part, err := reader.ReadSlice('\n')
		if len(part) > remaining {
			return nil, ErrStream
		}
		line = append(line, part...)
		remaining -= len(part)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

func providerFailure(ctx context.Context, fallback error) error {
	if errors.Is(context.Cause(ctx), ErrTimeout) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fallback
}
