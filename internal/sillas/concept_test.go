package sillas

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestConceptKeepsNickname(t *testing.T) {
	tests := []struct {
		name      string
		service   string
		staff     string
		want      string
		wantRunes int
	}{
		{
			name:      "short concept is unchanged",
			service:   "Corte",
			staff:     "Beto",
			want:      "Corte · Beto",
			wantRunes: 12,
		},
		{
			name:      "long service retains the nickname",
			service:   strings.Repeat("S", 40),
			staff:     "Lupita",
			want:      strings.Repeat("S", 31) + " · Lupita",
			wantRunes: 40,
		},
		{
			name:      "multibyte nickname counts as runes",
			service:   strings.Repeat("S", 36),
			staff:     "Ñoño",
			want:      strings.Repeat("S", 33) + " · Ñoño",
			wantRunes: 40,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := conceptOf(tt.service, tt.staff)
			if got != tt.want {
				t.Errorf("conceptOf() = %q, want %q", got, tt.want)
			}
			if gotRunes := utf8.RuneCountInString(got); gotRunes != tt.wantRunes {
				t.Errorf("concept has %d runes, want %d", gotRunes, tt.wantRunes)
			}
		})
	}
}
