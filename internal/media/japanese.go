package media

import "unicode"

// HasKana reports whether s is certainly Japanese.
func HasKana(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

// HasCJK also accepts titles written only in Han characters. Use it when the
// source already says the text is Japanese.
func HasCJK(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
			return true
		}
	}
	return false
}
