// Package i18n holds the words livw itself puts on a site. What a repository
// wrote in its workflows is shown as written.
package i18n

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Lang is a language livw can label a site in.
type Lang string

const (
	English  Lang = "en"
	Japanese Lang = "ja"
	Default       = English
)

var catalogs = map[Lang]map[string]string{English: en, Japanese: ja}

// Supported says whether there is a catalog for lang.
func Supported(lang Lang) bool { return catalogs[lang] != nil }

// List names the languages for a message.
func List() string {
	var out []string
	for _, l := range slices.Sorted(maps.Keys(catalogs)) {
		out = append(out, string(l))
	}
	return strings.Join(out, ", ")
}

// T gives the message for key. A key with no message is a mistake in livw.
func T(lang Lang, key string, args ...any) string {
	msg, ok := catalogs[lang][key]
	if !ok {
		panic("i18n: no message for " + key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}

// Event puts an event into words. One livw has no words for keeps its own name.
func Event(lang Lang, event string) string {
	if msg, ok := catalogs[lang]["event."+event]; ok {
		return msg
	}
	return event
}
