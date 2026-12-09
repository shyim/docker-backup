package main

import (
	"testing"

	"github.com/shyim/docker-backup/internal/config"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDaemonLabelPrefixFlagAndEnv(t *testing.T) {
	flag := daemonCmd.Flags().Lookup("label-prefix")
	require.NotNil(t, flag, "--label-prefix flag should be registered on daemon command")
	assert.Equal(t, config.LabelPrefix, flag.DefValue)

	tests := []struct {
		name      string
		args      []string
		env       string
		want      string
		wantError bool
	}{
		{
			name: "default prefix",
			want: config.LabelPrefix,
		},
		{
			name: "environment variable sets prefix",
			env:  "my-custom-foo",
			want: "my-custom-foo",
		},
		{
			name: "flag overrides environment variable",
			args: []string{"--label-prefix", "from-flag"},
			env:  "from-env",
			want: "from-flag",
		},
		{
			name: "explicit default flag overrides environment variable",
			args: []string{"--label-prefix", config.LabelPrefix},
			env:  "from-env",
			want: config.LabelPrefix,
		},
		{
			name:      "empty flag fails validation",
			args:      []string{"--label-prefix", ""},
			env:       "from-env",
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(config.EnvLabelPrefix, tt.env)

			testCfg := config.New()
			cmd := &cobra.Command{Use: "daemon"}
			cmd.Flags().StringVar(&testCfg.LabelPrefix, "label-prefix", testCfg.LabelPrefix, "Prefix for container labels")

			require.NoError(t, cmd.ParseFlags(tt.args))
			err := testCfg.ResolveLabelPrefix(cmd.Flags().Changed("label-prefix"))
			if tt.wantError {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, testCfg.LabelPrefix)
		})
	}
}

func TestDaemonLabelPrefixFlagBinding(t *testing.T) {
	flag := daemonCmd.Flags().Lookup("label-prefix")
	require.NotNil(t, flag)

	origPrefix := cfg.LabelPrefix
	origChanged := flag.Changed
	t.Cleanup(func() {
		cfg.LabelPrefix = origPrefix
		flag.Changed = origChanged
	})

	t.Setenv(config.EnvLabelPrefix, "from-env")
	require.NoError(t, daemonCmd.Flags().Set("label-prefix", "from-flag"))
	assert.Equal(t, "from-flag", cfg.LabelPrefix)
	require.NoError(t, cfg.ResolveLabelPrefix(daemonCmd.Flags().Changed("label-prefix")))
	assert.Equal(t, "from-flag", cfg.LabelPrefix)

	// Invalid prefix causes runDaemon to return an error immediately.
	require.NoError(t, daemonCmd.Flags().Set("label-prefix", "invalid."))
	err := runDaemon(daemonCmd, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid label prefix")
}
