package assistant

import (
	"encoding/json"
	"errors"
	"regexp"
)

var (
	ErrSensitive    = errors.New("recognized key in external request")
	ErrConfirmation = errors.New("external request requires explicit approval")
)

var keyPattern = regexp.MustCompile(
	`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|\b(?:sk-[a-zA-Z0-9_-]{16,}|(?:gh[pousr]_|github_pat_)[a-zA-Z0-9_]{20,}|xox[baprs]-[a-zA-Z0-9-]{10,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[a-zA-Z0-9_-]{35})\b`)
var emailPattern = regexp.MustCompile(`(?i)\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b`)
var credentialPattern = regexp.MustCompile(`(?i)\b((?:password|passwd|token|secret)[ \t]*[:=][ \t]*|bearer[ \t]+)(?:"[^"\r\n]+"|'[^'\r\n]+'|[^\s,;]+)`)

func reviewText(text string) (string, bool, error) {
	if keyPattern.MatchString(text) {
		return "", false, ErrSensitive
	}
	masked := credentialPattern.ReplaceAllString(text, "${1}[скрыто]")
	masked = emailPattern.ReplaceAllString(masked, "[скрыт email]")
	return masked, masked != text, nil
}

type RequestPreview struct {
	Provider string `json:"provider"`
	System   string `json:"system"`
	Question string `json:"question"`
	JSON     string `json:"json"`
	Bytes    int    `json:"bytes"`
	Masked   bool   `json:"masked"`
}

func reviewSources(sources []Source) error {
	for i := range sources {
		text, _, err := reviewText(sources[i].Text)
		if err != nil {
			return err
		}
		if text != sources[i].Text {
			sources[i].original = sources[i].Text
			sources[i].Text = text
		}
	}
	return nil
}

func makeRequest(settings Settings, question string) requestBody {
	return makeTaskRequest(settings, Question{Text: question}, systemPrompt)
}

func sourceBlock(source Source) string { return "\n\n[" + source.ID + "]\n" + source.Text }

func makeReview(settings Settings, question Question, questionMasked bool, sources []Source, contextMessages []message, contextReplies []ContextReply) ([]byte, *RequestPreview, error) {
	body := makeTaskRequestWithContext(settings, question, systemFor(question), contextMessages)
	masked := questionMasked
	for _, reply := range contextReplies {
		masked = masked || reply.Masked
	}
	current := len(body.Messages) - 1
	for _, source := range sources {
		body.Messages[current].Content += sourceBlock(source)
		masked = masked || source.original != ""
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, nil, ErrContext
	}
	return payload, &RequestPreview{Provider: "OpenRouter", System: body.Messages[0].Content, Question: question.Text,
		JSON: string(payload), Bytes: len(payload), Masked: masked}, nil
}
