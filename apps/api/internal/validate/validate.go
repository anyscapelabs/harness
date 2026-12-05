package validate

import (
	"net/mail"
	"strings"
	"unicode"
)

func Email(value string) (string, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || len(value) > 254 {
		return "", false
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value {
		return "", false
	}
	if !strings.Contains(value, ".") {
		return "", false
	}
	return value, true
}

func Code(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) != 6 {
		return "", false
	}
	for _, r := range value {
		if !unicode.IsDigit(r) {
			return "", false
		}
	}
	return value, true
}

func Name(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) < 1 || len(value) > 80 {
		return "", false
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && r != ' ' && r != '-' && r != '\'' {
			return "", false
		}
	}
	return value, true
}

func Text(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > max {
		return "", false
	}
	return value, true
}

func OneOf(value string, allowed []string) (string, bool) {
	value = strings.TrimSpace(value)
	for _, item := range allowed {
		if value == item {
			return value, true
		}
	}
	return "", false
}

func Phone(value string) (string, bool) {
	value = strings.TrimSpace(value)
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(value)
	if !strings.HasPrefix(value, "+") {
		return "", false
	}
	digits := value[1:]
	if len(digits) < 8 || len(digits) > 15 {
		return "", false
	}
	for _, r := range digits {
		if !unicode.IsDigit(r) {
			return "", false
		}
	}
	return "+" + digits, true
}

func DeviceID(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) < 8 || len(value) > 128 {
		return "", false
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return "", false
		}
	}
	return value, true
}
