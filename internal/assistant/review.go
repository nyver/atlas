package assistant

import (
	"errors"
	"regexp"
	"strings"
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

// buildRequest freezes the exact bytes used for budgeting, approval and
// generation. Bind edits and Git citations only to sources in those bytes.
func (p *prepared) buildRequest(candidates []Source, refining bool) ([]Source, *RequestPreview, error) {
	settings := p.profile.Settings
	body := makeTaskRequestWithContext(settings, p.question, p.system, p.contextMessages)
	payload, sources, err := budget(settings, body, candidates, refining)
	if err != nil {
		return nil, nil, err
	}
	p.payload = payload
	var targets []editTarget
	var changes []DiffFile
	masked := p.inputMasked
	for _, reply := range p.contextReplies {
		masked = masked || reply.Masked
	}
	for _, source := range sources {
		masked = masked || source.original != ""
		for _, target := range p.targets {
			if strings.EqualFold(target.path, source.Path) {
				target.sourceID = source.ID
				targets = append(targets, target)
				break
			}
		}
		for _, change := range p.changeRange {
			if change.Path == source.Path {
				change.ID = source.ID
				changes = append(changes, change)
				break
			}
		}
	}
	p.targets, p.changeFiles = targets, changes
	if settings.ProfileID != RouterProfile {
		return sources, nil, nil
	}
	return sources, &RequestPreview{Provider: "OpenRouter", System: p.system, Question: p.question.Text,
		JSON: string(payload), Bytes: len(payload), Masked: masked}, nil
}
