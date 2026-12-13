package app

import "testing"

func TestJunkPrompt(t *testing.T) {
	for _, s := range []string{"11;rgb:213d/2743/33e7", "gb:213d/2743/33e7\n", "rgb:ffff/ffff/ffff"} {
		if !junkPrompt.MatchString(s) {
			t.Errorf("not junk: %q", s)
		}
	}
	for _, s := range []string{"", "fix the rgb: colour bug", "please check 11;rgb", "hello"} {
		if junkPrompt.MatchString(s) {
			t.Errorf("real prompt treated as junk: %q", s)
		}
	}
}
