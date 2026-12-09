package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_DefaultsLabelPrefix(t *testing.T) {
	cfg := New()
	assert.Equal(t, LabelPrefix, cfg.LabelPrefix)
	assert.Equal(t, LabelPrefix, cfg.EffectiveLabelPrefix())
}

func TestEffectiveLabelPrefix(t *testing.T) {
	var nilCfg *Config
	assert.Equal(t, LabelPrefix, nilCfg.EffectiveLabelPrefix())

	emptyCfg := &Config{}
	assert.Equal(t, LabelPrefix, emptyCfg.EffectiveLabelPrefix())

	customCfg := &Config{LabelPrefix: "my-custom-foo"}
	assert.Equal(t, "my-custom-foo", customCfg.EffectiveLabelPrefix())
}

func TestResolveLabelPrefix(t *testing.T) {
	tests := []struct {
		name      string
		initial   string
		env       string
		flagSet   bool
		want      string
		wantError bool
	}{
		{
			name:    "default when unset",
			initial: LabelPrefix,
			want:    LabelPrefix,
		},
		{
			name:    "zero value config falls back to default",
			initial: "",
			want:    LabelPrefix,
		},
		{
			name:    "empty env var falls back to default",
			initial: LabelPrefix,
			env:     "",
			want:    LabelPrefix,
		},
		{
			name:    "env var sets custom prefix",
			initial: LabelPrefix,
			env:     "my-custom-foo",
			want:    "my-custom-foo",
		},
		{
			name:    "env var trims surrounding whitespace",
			initial: LabelPrefix,
			env:     "  my-custom-foo  ",
			want:    "my-custom-foo",
		},
		{
			name:    "dotted prefix is allowed",
			initial: LabelPrefix,
			env:     "com.example.docker-backup",
			want:    "com.example.docker-backup",
		},
		{
			name:    "CLI flag overrides env var",
			initial: "cli-prefix",
			env:     "env-prefix",
			flagSet: true,
			want:    "cli-prefix",
		},
		{
			name:    "CLI flag explicitly set to default overrides env var",
			initial: LabelPrefix,
			env:     "env-prefix",
			flagSet: true,
			want:    LabelPrefix,
		},
		{
			name:      "CLI flag explicitly set to empty returns error",
			initial:   "",
			env:       "env-prefix",
			flagSet:   true,
			wantError: true,
		},
		{
			name:      "whitespace-only env var returns error",
			initial:   LabelPrefix,
			env:       "   ",
			wantError: true,
		},
		{
			name:      "leading dot returns error",
			initial:   ".my-prefix",
			flagSet:   true,
			wantError: true,
		},
		{
			name:      "trailing dot returns error",
			initial:   "my-prefix.",
			flagSet:   true,
			wantError: true,
		},
		{
			name:      "internal whitespace returns error",
			initial:   "my prefix",
			flagSet:   true,
			wantError: true,
		},
		{
			name:      "equals sign returns error",
			initial:   "my=prefix",
			flagSet:   true,
			wantError: true,
		},
		{
			name:      "NUL byte returns error",
			initial:   "my\x00prefix",
			flagSet:   true,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(EnvLabelPrefix, tt.env)
			cfg := &Config{LabelPrefix: tt.initial}

			err := cfg.ResolveLabelPrefix(tt.flagSet)
			if tt.wantError {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.LabelPrefix)
		})
	}
}
