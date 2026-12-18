package cron

import (
	"testing"
	"time"

	"github.com/boykush/livw/internal/i18n"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestDescribe(t *testing.T) {
	tokyo, newYork, kolkata := zone(t, "Asia/Tokyo"), zone(t, "America/New_York"), zone(t, "Asia/Kolkata")
	honolulu, dubai := zone(t, "Pacific/Honolulu"), zone(t, "Asia/Dubai")
	for _, c := range []struct {
		expr   string
		zone   *time.Location
		en, ja string
	}{
		{"23 0 * * *", nil, "Daily at 00:23 UTC", "毎日 00:23 UTC"},
		{"0 0 * * 1-5", nil, "Weekdays at 00:00 UTC", "平日 00:00 UTC"},
		{"0 0 * * 0,6", nil, "Weekends at 00:00 UTC", "土日 00:00 UTC"},
		{"30 9 * * 1", nil, "Mondays at 09:30 UTC", "毎週月曜 09:30 UTC"},
		{"30 9 * * MON,wed,5", nil, "Mon, Wed, Fri at 09:30 UTC", "月・水・金曜 09:30 UTC"},
		{"0 0 * * 0-6", nil, "Daily at 00:00 UTC", "毎日 00:00 UTC"},
		{"0 0,12 * * *", nil, "Daily at 00:00, 12:00 UTC", "毎日 00:00, 12:00 UTC"},
		{"0 */6 * * *", nil, "Daily at 00:00, 06:00, 12:00, 18:00 UTC", "毎日 00:00, 06:00, 12:00, 18:00 UTC"},
		{"0 0 1 * *", nil, "Monthly on day 1 at 00:00 UTC", "毎月1日 00:00 UTC"},
		{"0 0 1,15 * *", nil, "Monthly on day 1, 15 at 00:00 UTC", "毎月1・15日 00:00 UTC"},
		{"*/15 9 * * *", nil, "Daily at 09:00, 09:15, 09:30, 09:45 UTC", "毎日 09:00, 09:15, 09:30, 09:45 UTC"},
		{"15 * * * *", nil, "Hourly at :15", "毎時 15分"},
		{"0,30 * * * *", nil, "Hourly at :00, :30", "毎時 00分, 30分"},
		{"*/15 * * * *", nil, "Every 15 minutes", "15分ごと"},
		{"* * * * *", nil, "Every minute", "毎分"},
		{"5 */2 * * *", nil, "Every 2 hours at :05", "2時間ごと 05分"},
		{"*/15 * * * 1-5", nil, "Weekdays, every 15 minutes UTC", "平日 15分ごと UTC"},
		{"0 * 1 * *", nil, "Monthly on day 1, hourly at :00 UTC", "毎月1日 毎時 00分 UTC"},

		// Another zone moves the time, and the day with it.
		{"23 0 * * *", tokyo, "Daily at 09:23 JST", "毎日 09:23 JST"},
		{"0 0 * * 1-5", tokyo, "Weekdays at 09:00 JST", "平日 09:00 JST"},
		{"0 20 * * 1-5", tokyo, "Tue, Wed, Thu, Fri, Sat at 05:00 JST", "火・水・木・金・土曜 05:00 JST"},
		{"0 20 * * 6", tokyo, "Sundays at 05:00 JST", "毎週日曜 05:00 JST"},
		{"0 3 * * 0", honolulu, "Saturdays at 17:00 HST", "毎週土曜 17:00 HST"},
		{"0 20 1 * *", tokyo, "Monthly on day 2 at 05:00 JST", "毎月2日 05:00 JST"},
		{"0 10,20 * * *", tokyo, "Daily at 05:00, 19:00 JST", "毎日 05:00, 19:00 JST"},
		{"0 0 * * *", kolkata, "Daily at 05:30 IST", "毎日 05:30 IST"},
		{"0 0 * * *", dubai, "Daily at 04:00 UTC+4", "毎日 04:00 UTC+4"},
		{"15 * * * *", tokyo, "Hourly at :15", "毎時 15分"},

		// Where the zone gives no sure answer, the time stays in UTC.
		{"0 20 31 * *", tokyo, "Monthly on day 31 at 20:00 UTC", "毎月31日 20:00 UTC"},
		{"0 3 1 * *", honolulu, "Monthly on day 1 at 03:00 UTC", "毎月1日 03:00 UTC"},
		{"0 10,20 * * 1", tokyo, "Mondays at 10:00, 20:00 UTC", "毎週月曜 10:00, 20:00 UTC"},
		{"0 12 * * *", newYork, "Daily at 12:00 UTC", "毎日 12:00 UTC"},
		{"15 * * * *", kolkata, "Hourly at :15 UTC", "毎時 15分 UTC"},
		{"*/15 * * * 1-5", tokyo, "Weekdays, every 15 minutes UTC", "平日 15分ごと UTC"},
	} {
		for lang, want := range map[i18n.Lang]string{i18n.English: c.en, i18n.Japanese: c.ja} {
			if got, ok := Describe(lang, c.expr, c.zone); !ok || got != want {
				t.Errorf("%s in %v, %s: got %q, want %q", c.expr, c.zone, lang, got, want)
			}
		}
	}
}

// What has no sure words is left as written.
func TestDescribeLeavesTheRest(t *testing.T) {
	for _, expr := range []string{
		"", "0 0 * *", "0 0 * * * *", "@daily",
		"0 0 1 1 *",      // a month
		"0 0 1 * 1",      // a day of the month or a day of the week
		"0 0 */2 * *",    // too many days
		"0 9-17 * * 1-5", // too many times
		"*/7 * * * *",    // uneven at the end of the hour
		"0 */5 * * *",    // uneven at the end of the day
		"*/5 9 * * *", "5/15 * * * *", "0 0 * * 7", "60 0 * * *", "0 24 * * *", "0 0 0 * *",
		"0 0 * * 5-1", "0 0 * * */0", "a 0 * * *", "0 0 * * MON/2", "0 -1 * * *", "0 +1 * * *",
	} {
		if got, ok := Describe(i18n.English, expr, nil); ok {
			t.Errorf("%q: got %q", expr, got)
		}
	}
}
