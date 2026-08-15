package contacts

import "testing"

func TestNormalizeADR(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			// Written straight into ADR, a plain address ends up in the post
			// office box component and renders as a stray line in clients.
			name: "plain text becomes the street component",
			in:   "Musterstr. 1, 12345 Berlin",
			want: ";;Musterstr. 1, 12345 Berlin;;;;",
		},
		{
			name: "structured value passes through",
			in:   ";;Musterstr. 1;Berlin;;12345;Germany",
			want: ";;Musterstr. 1;Berlin;;12345;Germany",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeADR(tc.in); got != tc.want {
				t.Errorf("normalizeADR(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
