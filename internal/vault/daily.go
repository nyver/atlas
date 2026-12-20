package vault

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

var ErrDailyMask = errors.New("invalid daily mask")

const DefaultDailyMask = "Daily/YYYY/MM/YYYY-MM-DD.md"

// ValidateDailyMask checks the calendar mask before any file operation.
func ValidateDailyMask(mask string) error {
	if mask == "" || len(mask) > 1024 || strings.ContainsAny(mask, "\\\x00") ||
		strings.HasPrefix(mask, "/") || strings.HasSuffix(mask, "/") || strings.Contains(mask, "//") {
		return ErrDailyMask
	}
	if !strings.Contains(mask, "YYYY") || !strings.Contains(mask, "MM") || !strings.Contains(mask, "DD") {
		return ErrDailyMask
	}
	extension := path.Ext(mask)
	if !strings.EqualFold(extension, ".md") || len(path.Base(mask)) <= len(extension) {
		return ErrDailyMask
	}
	expanded := replaceDateTokens(mask, "2028", "02", "29")
	if err := validateDailyPath(expanded); err != nil {
		return err
	}
	return nil
}

func validateDailyPath(relative string) error {
	if relative == "" || path.Clean(relative) != relative || strings.HasPrefix(relative, "/") ||
		strings.ContainsAny(relative, "\\:\x00") || !strings.EqualFold(path.Ext(relative), ".md") {
		return ErrDailyMask
	}
	parts := strings.Split(relative, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || !allowedName(part) {
			return ErrDailyMask
		}
	}
	if len(path.Base(relative)) <= len(path.Ext(relative)) {
		return ErrDailyMask
	}
	return nil
}

func replaceDateTokens(mask, year, month, day string) string {
	var builder strings.Builder
	for index := 0; index < len(mask); {
		switch {
		case strings.HasPrefix(mask[index:], "YYYY"):
			builder.WriteString(year)
			index += 4
		case strings.HasPrefix(mask[index:], "MM"):
			builder.WriteString(month)
			index += 2
		case strings.HasPrefix(mask[index:], "DD"):
			builder.WriteString(day)
			index += 2
		default:
			builder.WriteByte(mask[index])
			index++
		}
	}
	return builder.String()
}

// ResolveDailyPath expands the mask with the local calendar fields of now.
// Every occurrence of YYYY, MM and DD uses the same instant and location.
func ResolveDailyPath(mask string, now time.Time) (string, error) {
	if err := ValidateDailyMask(mask); err != nil {
		return "", err
	}
	year, month, day := now.Date()
	relative := replaceDateTokens(mask, fmt.Sprintf("%04d", year), fmt.Sprintf("%02d", int(month)), fmt.Sprintf("%02d", day))
	if err := validateDailyPath(relative); err != nil {
		return "", err
	}
	return relative, nil
}

func (w *Workspace) nowTime() time.Time {
	if w.clock != nil {
		return w.clock()
	}
	return time.Now()
}

func localDate(now time.Time) string {
	year, month, day := now.Date()
	return fmt.Sprintf("%04d-%02d-%02d", year, int(month), day)
}
