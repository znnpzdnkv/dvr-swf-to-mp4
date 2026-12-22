package i18n

import (
	"regexp"
	"testing"
)

var verb = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)

// Every key must exist in all languages with the same format verbs,
// otherwise a translation could crash or garble a message.
func TestCatalogsConsistent(t *testing.T) {
	for key, enMsg := range en {
		ruMsg, ok := ru[key]
		if !ok {
			t.Errorf("key %q missing in ru", key)
			continue
		}
		if a, b := verb.FindAllString(enMsg, -1), verb.FindAllString(ruMsg, -1); len(a) != len(b) {
			t.Errorf("key %q: format verbs differ: en=%v ru=%v", key, a, b)
		}
	}
	for key := range ru {
		if _, ok := en[key]; !ok {
			t.Errorf("key %q missing in en", key)
		}
	}
}

func TestFallback(t *testing.T) {
	Set(RU)
	defer Set(EN)
	if got := T("no.such.key"); got != "no.such.key" {
		t.Errorf("unknown key = %q", got)
	}
	if Parse("xx") != EN {
		t.Error("unknown language must parse to EN")
	}
}
