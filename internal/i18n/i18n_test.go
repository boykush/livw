package i18n

import "testing"

func TestCatalogsHaveTheSameKeys(t *testing.T) {
	for lang, messages := range catalogs {
		for key := range en {
			if messages[key] == "" {
				t.Errorf("%s has no message for %s", lang, key)
			}
		}
		for key := range messages {
			if en[key] == "" {
				t.Errorf("%s has %s, which en does not", lang, key)
			}
		}
	}
}
