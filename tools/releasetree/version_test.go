package main

import "testing"

func TestReleaseVersion(t *testing.T) {
	tests := []struct {
		version string
		pre     bool
		wantErr bool
	}{
		{"1.0.0", false, false},
		{"0.9.0", false, false},
		{"0.9.0-beta.1", true, false},
		{"1.0.0-rc.1", true, false},
		{"0.9.0-beta.12", true, false},
		{"v1.0.0", false, true},
		{"1.0", false, true},
		{"01.0.0", false, true},
		{"", false, true},
		{"1.0.0+build.5", false, true},
		{"1.0.0-beta.1+build.5", false, true},
		{"0.0.0-dev", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			pre, err := releaseVersion(tt.version)
			if (err != nil) != tt.wantErr {
				t.Fatalf("releaseVersion(%q) error = %v, wantErr %v", tt.version, err, tt.wantErr)
			}
			if err == nil && pre != tt.pre {
				t.Errorf("releaseVersion(%q) prerelease = %v, want %v", tt.version, pre, tt.pre)
			}
		})
	}
}

func TestTagVersion(t *testing.T) {
	tests := []struct {
		tag     string
		want    string
		wantErr bool
	}{
		{"v1.0.0", "1.0.0", false},
		{"v0.9.0-beta.1", "0.9.0-beta.1", false},
		{"1.0.0", "", true},
		{"v1", "", true},
		{"vv1.0.0", "", true},
		{"refs/tags/v1.0.0", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			got, err := tagVersion(tt.tag)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("tagVersion(%q) = %q, %v; want %q, error %v", tt.tag, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
