// Package i18n formats Bothy's own desktop messages. Command output and
// identifiers are data and must never be used as message keys.
package i18n

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/jeandeaual/go-locale"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed de.json
var german []byte

type catalogue struct {
	messages map[string]string
	printer  *message.Printer
}

// The app's windows and asynchronous sessions share one immutable language snapshot.
var active atomic.Pointer[catalogue] //nolint:gochecknoglobals // A language switch applies to every open desktop window.

// SetLanguage selects a desktop language. Unknown locales fall back to English.
func SetLanguage(choice string) {
	if choice == "" || choice == "system" {
		choice, _ = locale.GetLocale()
	}
	next := &catalogue{printer: message.NewPrinter(language.BritishEnglish)}
	if tag, err := language.Parse(choice); err == nil {
		base, _, _ := tag.Raw()
		if base.String() == "de" {
			if err := json.Unmarshal(german, &next.messages); err != nil {
				panic(err)
			}
			next.printer = message.NewPrinter(language.German)
		}
	}
	active.Store(next)
}

// T resolves an English message key, then formats its arguments in the active locale.
func T(key string, args ...any) string {
	c := active.Load()
	if c == nil {
		if len(args) == 0 {
			return key
		}
		return message.NewPrinter(language.BritishEnglish).Sprintf(key, args...)
	}
	text := cmp.Or(c.messages[key], key)
	if len(args) == 0 {
		return text
	}
	return c.printer.Sprintf(text, args...)
}

// N formats a count using the singular or plural message in English or German.
func N(one, many string, count int) string {
	if count == 1 {
		return T(one, count)
	}
	return T(many, count)
}

// Time formats a clock reading without changing its time zone.
func Time(t time.Time) string {
	return t.Format(time.TimeOnly)
}

// DateTime formats a localised date and clock reading.
func DateTime(t time.Time) string {
	return t.Format(T("02/01/2006 15:04:05"))
}
