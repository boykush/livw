// Package cron puts a schedule's cron expression into words. One it has no
// sure words for is left to be shown as written: a wrong time is worse than a
// hard one.
package cron

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/boykush/livw/internal/i18n"
)

// most is how many times of day, or days of a month, still read as a list.
const most = 4

// Describe says when expr runs, in lang. GitHub reads a cron in UTC, and zone
// is where the times are shown instead: nil is UTC. A time that is not the
// same in zone all year, or on a day zone has no sure name for, stays in UTC.
// ok is false when expr is not one Describe can say.
func Describe(lang i18n.Lang, expr string, zone *time.Location) (text string, ok bool) {
	f := strings.Fields(expr)
	if len(f) != 5 || f[3] != "*" {
		return "", false
	}
	// With both kinds of day given, cron runs on either, which no short phrase says.
	if f[2] != "*" && f[4] != "*" {
		return "", false
	}
	s := schedule{lang: lang}
	var hours []int
	if s.minutes, ok = field(f[0], 0, 59, nil); !ok {
		return "", false
	}
	if hours, ok = field(f[1], 0, 23, nil); !ok {
		return "", false
	}
	if s.dom, ok = field(f[2], 1, 31, nil); !ok {
		return "", false
	}
	if s.dow, ok = field(f[4], 0, 6, weekdays); !ok {
		return "", false
	}
	if f[2] == "*" {
		s.dom = nil
	}
	if len(s.dow) == 7 {
		s.dow = nil
	}
	if len(s.dom) > most {
		return "", false
	}
	if len(s.minutes)*len(hours) <= most {
		for _, h := range hours {
			for _, m := range s.minutes {
				s.times = append(s.times, h*60+m)
			}
		}
		return s.at(zone), true
	}
	return s.every(f[0], f[1], len(hours), zone)
}

var weekdays = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

// field lists the numbers one field of a cron allows, in order.
func field(src string, lo, hi int, names []string) ([]int, bool) {
	num := func(s string) (int, bool) {
		if i := slices.Index(names, strings.ToUpper(s)); i >= 0 {
			return lo + i, true
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		n, err := strconv.Atoi(s)
		return n, err == nil && n >= lo && n <= hi
	}
	var out []int
	for _, part := range strings.Split(src, ",") {
		span, step, stepped := strings.Cut(part, "/")
		by := 1
		if stepped {
			n, ok := num(step)
			if !ok || n < 1 || slices.Contains(names, strings.ToUpper(step)) {
				return nil, false
			}
			by = n
		}
		from, to := lo, hi
		if span != "*" {
			a, b, ranged := strings.Cut(span, "-")
			// A step needs a range to step through.
			if !ranged && stepped {
				return nil, false
			}
			var ok bool
			if from, ok = num(a); !ok {
				return nil, false
			}
			to = from
			if ranged {
				if to, ok = num(b); !ok || to < from {
					return nil, false
				}
			}
		}
		for n := from; n <= to; n += by {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out, true
}

// schedule is a cron read: the days it runs on, and when in them.
type schedule struct {
	lang     i18n.Lang
	minutes  []int
	times    []int // minutes into the day
	dom, dow []int // nil is every day
}

// at says a schedule that runs at a few times of day.
func (s schedule) at(zone *time.Location) string {
	label := "UTC"
	if l, off, ok := fixed(zone); ok {
		if moved, ok := s.moved(off); ok {
			s, label = moved, l
		}
	}
	var times []string
	for _, t := range s.times {
		times = append(times, fmt.Sprintf("%02d:%02d", t/60, t%60))
	}
	return i18n.T(s.lang, "cron.at", s.days(), strings.Join(times, ", ")) + " " + label
}

// every says a schedule that runs round the clock. It reads the same in any
// zone a whole number of hours from UTC, unless it keeps to some days.
func (s schedule) every(minute, hour string, hours int, zone *time.Location) (string, bool) {
	var how string
	n, stepped := strings.CutPrefix(minute, "*/")
	gap, _ := strconv.Atoi(n)
	h, hourly := strings.CutPrefix(hour, "*/")
	hgap, _ := strconv.Atoi(h)
	// Hours a day does not divide into are uneven where it ends.
	even := hourly && 24%hgap == 0 && len(s.minutes) == 1
	switch {
	case hours < 24 && !even:
		return "", false
	case hours < 24:
		how = i18n.T(s.lang, "cron.hours", hgap, i18n.T(s.lang, "cron.minute", s.minutes[0]))
	case len(s.minutes) == 60:
		how = i18n.T(s.lang, "cron.each-minute")
	case stepped && 60%gap == 0:
		how = i18n.T(s.lang, "cron.minutes", gap)
	case len(s.minutes) <= most:
		var at []string
		for _, m := range s.minutes {
			at = append(at, i18n.T(s.lang, "cron.minute", m))
		}
		how = i18n.T(s.lang, "cron.hourly", strings.Join(at, ", "))
	default:
		return "", false
	}
	_, off, known := fixed(zone)
	if s.dom == nil && s.dow == nil && known && off%60 == 0 {
		return upper(how), true
	}
	if s.dom != nil || s.dow != nil {
		how = i18n.T(s.lang, "cron.on", s.days(), how)
	}
	return upper(how) + " UTC", true
}

// fixed gives the name of zone and how many minutes ahead of UTC it is. ok is
// false for a zone that changes its clocks: there a cron runs at two local
// times a year.
func fixed(zone *time.Location) (label string, minutes int, ok bool) {
	if zone == nil {
		return "UTC", 0, true
	}
	year := time.Now().Year()
	for m := time.January; m <= time.December; m++ {
		name, sec := time.Date(year, m, 1, 0, 0, 0, 0, zone).Zone()
		if m > time.January && sec/60 != minutes {
			return "", 0, false
		}
		label, minutes = name, sec/60
	}
	// A zone with no letters of its own is named by its distance.
	if strings.HasPrefix(label, "+") || strings.HasPrefix(label, "-") {
		label = fmt.Sprintf("UTC%+d", minutes/60)
		if minutes%60 != 0 {
			label += fmt.Sprintf(":%02d", max(minutes, -minutes)%60)
		}
	}
	return label, minutes, true
}

// moved gives the schedule in a zone off minutes ahead of UTC. ok is false
// when the days do not follow: times that land on different days, or a day of
// the month that the next month may begin on.
func (s schedule) moved(off int) (schedule, bool) {
	const day = 24 * 60
	out := schedule{lang: s.lang}
	shift := 0
	for i, t := range s.times {
		t += off
		by := 0
		switch {
		case t < 0:
			by, t = -1, t+day
		case t >= day:
			by, t = 1, t-day
		}
		if i > 0 && by != shift && (s.dom != nil || s.dow != nil) {
			return s, false
		}
		shift = by
		out.times = append(out.times, t)
	}
	slices.Sort(out.times)
	for _, d := range s.dow {
		out.dow = append(out.dow, (d+shift+7)%7)
	}
	slices.Sort(out.dow)
	for _, d := range s.dom {
		// Day 28 is the last one every month has.
		if d+shift < 1 || d > 28 || d+shift > 28 {
			return s, false
		}
		out.dom = append(out.dom, d+shift)
	}
	return out, true
}

// days says which days a schedule runs on.
func (s schedule) days() string {
	list := func(key string, days []int) string {
		var names []string
		for _, d := range days {
			name := strconv.Itoa(d)
			if key == "cron.days" {
				name = i18n.T(s.lang, "cron.day."+name)
			}
			names = append(names, name)
		}
		return i18n.T(s.lang, key, strings.Join(names, i18n.T(s.lang, "cron.and")))
	}
	switch {
	case s.dom != nil:
		return list("cron.monthly", s.dom)
	case s.dow == nil:
		return i18n.T(s.lang, "cron.daily")
	case slices.Equal(s.dow, []int{1, 2, 3, 4, 5}):
		return i18n.T(s.lang, "cron.weekdays")
	case slices.Equal(s.dow, []int{0, 6}):
		return i18n.T(s.lang, "cron.weekends")
	case len(s.dow) == 1:
		return i18n.T(s.lang, "cron.weekly."+strconv.Itoa(s.dow[0]))
	}
	return list("cron.days", s.dow)
}

func upper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
