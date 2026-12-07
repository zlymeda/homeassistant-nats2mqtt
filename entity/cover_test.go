package entity

import (
	"slices"
	"testing"
)

func TestCoverMeta_ExtraTopics(t *testing.T) {
	tests := []struct {
		name string
		meta CoverMeta
		want []string
	}{
		{"plain", CoverMeta{}, []string{"cmd"}},
		{"position", CoverMeta{SupportPosition: true}, []string{"cmd", "pos", "set_pos"}},
		{"tilt", CoverMeta{SupportTilt: true}, []string{"cmd", "tilt_status", "tilt_cmd"}},
		{"both", CoverMeta{SupportPosition: true, SupportTilt: true}, []string{"cmd", "pos", "set_pos", "tilt_status", "tilt_cmd"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.meta.GetExtraTopics(); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
