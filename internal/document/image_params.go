package document

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const (
	ImageMarkerPrefix = "<!--atlas-image "
	MaxImageWidth     = 1200
)

var ErrImageParams = errors.New("invalid image parameters")

type ImageParams struct {
	Width   int    `json:"width,omitempty"`
	Caption string `json:"caption,omitempty"`
}

type ImageOccurrence struct {
	Start           int
	End             int
	LinkStart       int
	LinkEnd         int
	MarkerStart     int
	MarkerEnd       int
	Wiki            bool
	LinkRaw         string
	MarkerRaw       string
	TargetRaw       string
	LabelRaw        string
	LegacyWikiWidth bool
	Width           int
	Caption         string
}

var imageTargetPattern = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|svg)$`)
var legacyWidthPattern = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)

func isImageTarget(target string) bool {
	value := strings.TrimSpace(strings.SplitN(target, "#", 2)[0])
	if value == "" || strings.HasPrefix(value, "/") || strings.HasPrefix(value, "\\") {
		return false
	}
	if len(value) > 1 && value[1] == ':' {
		return false
	}
	return imageTargetPattern.MatchString(value)
}

func ParseImageMarker(text string, at int) (width int, caption string, end int, ok bool) {
	if at < 0 || !strings.HasPrefix(text[at:], ImageMarkerPrefix) {
		return 0, "", 0, false
	}
	bodyStart := at + len(ImageMarkerPrefix)
	closeAt := strings.Index(text[bodyStart:], "-->")
	if closeAt < 0 {
		return 0, "", 0, false
	}
	raw := text[bodyStart : bodyStart+closeAt]
	if raw == "" || strings.Contains(raw, "-->") {
		return 0, "", 0, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &object); err != nil || object == nil {
		return 0, "", 0, false
	}
	for key := range object {
		if key != "width" && key != "caption" {
			return 0, "", 0, false
		}
	}
	if value, present := object["width"]; present {
		if err := json.Unmarshal(value, &width); err != nil || width < 1 || width > MaxImageWidth {
			return 0, "", 0, false
		}
	}
	if value, present := object["caption"]; present {
		if err := json.Unmarshal(value, &caption); err != nil {
			return 0, "", 0, false
		}
	}
	return width, caption, bodyStart + closeAt + 3, true
}

func escapeMarkerJSON(value string) string {
	var out strings.Builder
	for _, character := range value {
		switch character {
		case '<':
			out.WriteString(`\u003c`)
		case '>':
			out.WriteString(`\u003e`)
		case '-':
			out.WriteString(`\u002d`)
		case '&':
			out.WriteString(`\u0026`)
		default:
			out.WriteRune(character)
		}
	}
	return out.String()
}

func EncodeImageMarker(params ImageParams) string {
	if params.Width < 0 || params.Width > MaxImageWidth || (params.Width > 0 && params.Width < 1) {
		return ""
	}
	parts := []string{}
	if params.Width > 0 {
		parts = append(parts, `"width":`+strconv.Itoa(params.Width))
	}
	if params.Caption != "" {
		encoded, err := json.Marshal(params.Caption)
		if err != nil {
			return ""
		}
		parts = append(parts, `"caption":`+escapeMarkerJSON(string(encoded)))
	}
	if len(parts) == 0 {
		return ""
	}
	return ImageMarkerPrefix + "{" + strings.Join(parts, ",") + "}-->"
}

func isEscaped(text string, at int) bool {
	slashes := 0
	for index := at - 1; index >= 0 && text[index] == '\\'; index-- {
		slashes++
	}
	return slashes%2 == 1
}

func scanImageLine(line string, offset int, output *[]ImageOccurrence) {
	for index := 0; index < len(line); {
		character := line[index]
		if character == '`' {
			run := 0
			for index+run < len(line) && line[index+run] == '`' {
				run++
			}
			closing := strings.Index(line[index+run:], strings.Repeat("`", run))
			if closing >= 0 {
				index += run + closing + run
			} else {
				return
			}
			continue
		}
		if strings.HasPrefix(line[index:], "<!--") {
			closing := strings.Index(line[index+4:], "-->")
			if closing < 0 {
				return
			}
			index += 4 + closing + 3
			continue
		}
		if strings.HasPrefix(line[index:], "![[") && !isEscaped(line, index) {
			closingRelative := strings.Index(line[index+3:], "]]")
			if closingRelative > 0 && closingRelative <= 2048 {
				closing := index + 3 + closingRelative
				content := line[index+3 : closing]
				if !strings.ContainsAny(content, "[]\n") {
					pipe := strings.Index(content, "|")
					targetRaw, labelRaw := content, ""
					if pipe >= 0 {
						targetRaw, labelRaw = content[:pipe], content[pipe+1:]
					}
					target := strings.TrimSpace(targetRaw)
					if target != "" && isImageTarget(target) {
						linkStart, linkEnd := offset+index, offset+closing+2
						markerWidth, markerCaption, markerEnd, hasMarker := 0, "", 0, false
						if index+3+closingRelative+2 < len(line) {
							markerWidth, markerCaption, markerEnd, hasMarker = ParseImageMarker(line, closing+2)
						}
						label := strings.TrimSpace(labelRaw)
						legacy := legacyWidthPattern.MatchString(label)
						legacyWidth := 0
						if legacy {
							parsed, err := strconv.Atoi(label)
							if err != nil || parsed > MaxImageWidth {
								legacy = false
							} else {
								legacyWidth = parsed
							}
						}
						width := markerWidth
						if width == 0 {
							width = legacyWidth
						}
						end := linkEnd
						markerStart, markerEndAbs, markerRaw := -1, -1, ""
						if hasMarker {
							markerStart, markerEndAbs, end = linkEnd, offset+markerEnd, offset+markerEnd
							markerRaw = line[closing+2 : markerEnd]
						}
						*output = append(*output, ImageOccurrence{
							Start: linkStart, End: end, LinkStart: linkStart, LinkEnd: linkEnd,
							MarkerStart: markerStart, MarkerEnd: markerEndAbs, Wiki: true,
							LinkRaw: line[index : closing+2], MarkerRaw: markerRaw, TargetRaw: targetRaw, LabelRaw: labelRaw,
							LegacyWikiWidth: legacy, Width: width, Caption: markerCaption,
						})
						if hasMarker {
							index = markerEnd
						} else {
							index = closing + 2
						}
						continue
					}
				}
			}
		}
		if strings.HasPrefix(line[index:], "![") && !isEscaped(line, index) {
			labelEnd := -1
			for at := index + 2; at < len(line); at++ {
				if line[at] == '\\' {
					at++
					continue
				}
				if line[at] == ']' {
					labelEnd = at
					break
				}
				if line[at] == '[' || line[at] == '\n' {
					break
				}
			}
			if labelEnd > 0 && labelEnd+1 < len(line) && line[labelEnd+1] == '(' {
				destinationEnd := findDestinationEnd(line, labelEnd+2)
				if destinationEnd > 0 {
					inner := strings.TrimSpace(line[labelEnd+2 : destinationEnd])
					targetRaw := inner
					if strings.HasPrefix(inner, "<") && strings.HasSuffix(inner, ">") {
						targetRaw = inner[1 : len(inner)-1]
					} else if fields := strings.Fields(inner); len(fields) > 0 {
						targetRaw = fields[0]
					} else {
						targetRaw = ""
					}
					if targetRaw != "" && isImageTarget(targetRaw) {
						linkStart, linkEnd := offset+index, offset+destinationEnd+1
						width, caption, markerEnd, hasMarker := 0, "", 0, false
						if destinationEnd+1 < len(line) {
							width, caption, markerEnd, hasMarker = ParseImageMarker(line, destinationEnd+1)
						}
						end := linkEnd
						markerStart, markerEndAbs, markerRaw := -1, -1, ""
						if hasMarker {
							markerStart, markerEndAbs, end = linkEnd, offset+markerEnd, offset+markerEnd
							markerRaw = line[destinationEnd+1 : markerEnd]
						}
						*output = append(*output, ImageOccurrence{
							Start: linkStart, End: end, LinkStart: linkStart, LinkEnd: linkEnd,
							MarkerStart: markerStart, MarkerEnd: markerEndAbs, Wiki: false,
							LinkRaw: line[index : destinationEnd+1], MarkerRaw: markerRaw, TargetRaw: targetRaw,
							LabelRaw: line[index+2 : labelEnd], Width: width, Caption: caption,
						})
						if hasMarker {
							index = markerEnd
						} else {
							index = destinationEnd + 1
						}
						continue
					}
				}
			}
		}
		index++
	}
}

func findDestinationEnd(line string, from int) int {
	depth := 0
	angle, quote := false, byte(0)
	for index := from; index < len(line); index++ {
		character := line[index]
		if character == '\\' {
			index++
			continue
		}
		if quote != 0 {
			if character == quote {
				quote = 0
			}
			continue
		}
		if angle {
			if character == '>' {
				angle = false
			}
			continue
		}
		if character == '<' && depth == 0 {
			angle = true
			continue
		}
		if character == '"' || character == '\'' {
			quote = character
			continue
		}
		if character == '(' {
			depth++
		} else if character == ')' {
			if depth == 0 {
				return index
			}
			depth--
		}
	}
	return -1
}

func ScanImageOccurrences(text string) []ImageOccurrence {
	output := []ImageOccurrence{}
	fenceCharacter := byte(0)
	fenceLength := 0
	offset := 0
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if indent <= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			marker := trimmed[0]
			run := 0
			for run < len(trimmed) && trimmed[run] == marker {
				run++
			}
			if fenceCharacter == 0 {
				fenceCharacter, fenceLength = marker, run
			} else if marker == fenceCharacter && run >= fenceLength && strings.TrimSpace(trimmed) == strings.Repeat(string(marker), run) {
				fenceCharacter, fenceLength = 0, 0
			}
			offset += len(rawLine) + 1
			continue
		}
		if fenceCharacter == 0 {
			scanImageLine(line, offset, &output)
		}
		offset += len(rawLine) + 1
	}
	return output
}

func OccurrenceAt(text string, from, to int) (ImageOccurrence, bool) {
	start, end := from, to
	if start > end {
		start, end = end, start
	}
	occurrences := ScanImageOccurrences(text)
	for _, occurrence := range occurrences {
		if (start >= occurrence.Start && start <= occurrence.End) ||
			(end > occurrence.Start && start < occurrence.End) ||
			(start <= occurrence.LinkStart && end >= occurrence.LinkEnd) {
			return occurrence, true
		}
	}
	for _, occurrence := range occurrences {
		if occurrence.Start >= start && occurrence.End <= end {
			return occurrence, true
		}
	}
	return ImageOccurrence{}, false
}

func NormalizeImageParams(params ImageParams) (ImageParams, error) {
	if params.Width < 0 || params.Width > MaxImageWidth {
		return ImageParams{}, ErrImageParams
	}
	return ImageParams{Width: params.Width, Caption: params.Caption}, nil
}

func FormatImageOccurrence(occurrence ImageOccurrence, params ImageParams) (string, error) {
	normalized, err := NormalizeImageParams(params)
	if err != nil {
		return "", err
	}
	link := occurrence.LinkRaw
	if occurrence.Wiki && occurrence.LegacyWikiWidth {
		if !strings.HasPrefix(link, "![[") || !strings.HasSuffix(link, "]]") {
			return "", ErrImageParams
		}
		inner := link[3 : len(link)-2]
		target := inner
		if pipe := strings.Index(inner, "|"); pipe >= 0 {
			target = inner[:pipe]
		}
		if normalized.Width > 0 {
			link = "![[" + target + "|" + strconv.Itoa(normalized.Width) + "]]"
		} else {
			link = "![[" + target + "]]"
		}
	}
	markerWidth := normalized.Width
	if occurrence.Wiki && occurrence.LegacyWikiWidth {
		markerWidth = 0
	}
	return link + EncodeImageMarker(ImageParams{Width: markerWidth, Caption: normalized.Caption}), nil
}

func ApplyImageParams(text string, occurrence ImageOccurrence, params ImageParams) (string, error) {
	if occurrence.Start < 0 || occurrence.End > len(text) || occurrence.LinkStart < 0 || occurrence.LinkEnd > len(text) ||
		text[occurrence.LinkStart:occurrence.LinkEnd] != occurrence.LinkRaw {
		return "", ErrImageParams
	}
	raw := occurrence.LinkRaw + occurrence.MarkerRaw
	if occurrence.End-occurrence.Start != len(raw) || text[occurrence.Start:occurrence.End] != raw {
		return "", ErrImageParams
	}
	replacement, err := FormatImageOccurrence(occurrence, params)
	if err != nil {
		return "", err
	}
	return text[:occurrence.Start] + replacement + text[occurrence.End:], nil
}
