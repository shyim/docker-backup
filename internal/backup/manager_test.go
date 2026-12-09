package backup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/shyim/docker-backup/internal/config"
	"github.com/shyim/docker-backup/internal/docker"
	"github.com/shyim/docker-backup/internal/notification"
	"github.com/shyim/docker-backup/internal/retention"
	"github.com/shyim/docker-backup/internal/scheduler"
	"github.com/shyim/docker-backup/internal/storage"
	_ "github.com/shyim/docker-backup/internal/storages/local"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubBackupType struct {
	name string
}

func (s *stubBackupType) Name() string          { return s.name }
func (s *stubBackupType) FileExtension() string { return ".bak" }
func (s *stubBackupType) Validate(_ *docker.ContainerInfo) error {
	return nil
}
func (s *stubBackupType) Backup(_ context.Context, _ *docker.ContainerInfo, _ *docker.Client, _ io.Writer) error {
	return nil
}
func (s *stubBackupType) Restore(_ context.Context, _ *docker.ContainerInfo, _ *docker.Client, _ io.Reader) error {
	return nil
}

func newMockDockerClient(t *testing.T, containers []container.InspectResponse) *docker.Client {
	t.Helper()

	byID := make(map[string]container.InspectResponse, len(containers))
	summaries := make([]container.Summary, 0, len(containers))
	for _, c := range containers {
		byID[c.ID] = c
		summaries = append(summaries, container.Summary{
			ID:     c.ID,
			Names:  []string{c.Name},
			Labels: c.Config.Labels,
		})
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/_ping" || strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("API-Version", "1.45")
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode(summaries)
		case strings.Contains(r.URL.Path, "/containers/") && strings.HasSuffix(r.URL.Path, "/json"):
			parts := strings.Split(r.URL.Path, "/")
			id := parts[len(parts)-2]
			resp, ok := byID[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	cli, err := docker.NewClient(ts.URL)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = cli.Close()
	})
	return cli
}

func makeInspectContainer(id, name string, labels map[string]string) container.InspectResponse {
	return container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{
			ID:    id,
			Name:  "/" + name,
			State: &container.State{Running: true},
		},
		Config: &container.Config{
			Labels: labels,
		},
	}
}

func TestManagerCustomLabelPrefix(t *testing.T) {
	const testBackupType = "test-prefix-stub"
	Register(&stubBackupType{name: testBackupType})

	mockContainers := []container.InspectResponse{
		makeInspectContainer("111111111111", "default-only", map[string]string{
			"docker-backup.enable":      "true",
			"docker-backup.db.type":     testBackupType,
			"docker-backup.db.schedule": "0 3 * * *",
		}),
		makeInspectContainer("222222222222", "custom-only", map[string]string{
			"my-custom-foo.enable":      "true",
			"my-custom-foo.db.type":     testBackupType,
			"my-custom-foo.db.schedule": "0 4 * * *",
		}),
		makeInspectContainer("333333333333", "shared", map[string]string{
			"docker-backup.enable":          "true",
			"docker-backup.db.type":         testBackupType,
			"docker-backup.db.schedule":     "0 3 * * *",
			"my-custom-foo.enable":          "true",
			"my-custom-foo.custom.type":     testBackupType,
			"my-custom-foo.custom.schedule": "0 5 * * *",
		}),
	}

	dockerClient := newMockDockerClient(t, mockContainers)
	pools, err := storage.NewPoolManager(map[string]*config.StoragePool{
		"local": {Type: "local", Options: map[string]string{"path": t.TempDir()}},
	}, "local")
	require.NoError(t, err)

	cfg := config.New()
	cfg.LabelPrefix = "my-custom-foo"

	sched := scheduler.New()
	mgr := NewManager(dockerClient, pools, sched, retention.New(pools), notification.NewManager(), cfg)

	ctx := context.Background()

	// syncContainers should only pick up containers matching my-custom-foo.*
	require.NoError(t, mgr.syncContainers(ctx))

	tracked := mgr.GetContainers()
	require.Len(t, tracked, 2)

	byName := make(map[string]ContainerInfo, len(tracked))
	for _, c := range tracked {
		byName[c.ContainerName] = c
	}
	assert.NotContains(t, byName, "default-only")
	require.Contains(t, byName, "custom-only")
	require.Contains(t, byName, "shared")
	require.Len(t, byName["shared"].Backups, 1)
	assert.Equal(t, "custom", byName["shared"].Backups[0].Name)
	assert.Equal(t, "0 5 * * *", byName["shared"].Backups[0].Schedule)

	// Reset tracked state to verify addContainer and findContainerConfig also honor LabelPrefix.
	mgr.containers = make(map[string]*config.ContainerConfig)

	mgr.addContainer(ctx, "111111111111")
	assert.Empty(t, mgr.GetContainers(), "addContainer should ignore containers with only default prefix")

	mgr.addContainer(ctx, "222222222222")
	require.Len(t, mgr.GetContainers(), 1)
	assert.Equal(t, "custom-only", mgr.GetContainers()[0].ContainerName)

	// findContainerConfig fallback to Docker lookup should also use LabelPrefix.
	mgr.containers = make(map[string]*config.ContainerConfig)

	defaultCfg, _, err := mgr.findContainerConfig(ctx, "default-only")
	require.NoError(t, err)
	assert.False(t, defaultCfg.Enabled)

	customCfg, id, err := mgr.findContainerConfig(ctx, "custom-only")
	require.NoError(t, err)
	assert.Equal(t, "222222222222", id)
	assert.True(t, customCfg.Enabled)
	require.Len(t, customCfg.Backups, 1)
	assert.Equal(t, "db", customCfg.Backups[0].Name)
}

func TestFolderBackupLifecycle(t *testing.T) {
	for _, folder := range []string{"", "sw6"} {
		t.Run("folder="+folder, func(t *testing.T) {
			ctx := context.Background()
			pools, err := storage.NewPoolManager(map[string]*config.StoragePool{
				"first":  {Type: "local", Options: map[string]string{"path": t.TempDir()}},
				"second": {Type: "local", Options: map[string]string{"path": t.TempDir()}},
			}, "first")
			require.NoError(t, err)
			cfg := &config.ContainerConfig{ContainerName: "sw6-sql", Folder: folder, Backups: []config.BackupConfig{
				{Name: "files", BackupType: "volume", Storage: "first"},
				{Name: "db", BackupType: "mysql", Storage: "second"},
			}}
			m := &Manager{poolManager: pools, containers: map[string]*config.ContainerConfig{"id": cfg}}
			prefix := "sw6-sql/"
			if folder != "" {
				prefix = folder + "/" + prefix
			}
			require.Equal(t, prefix, cfg.BackupPrefix())
			key := m.generateBackupKey(strings.TrimSuffix(cfg.BackupPrefix(), "/"), "db", ".tar.zst", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			require.Equal(t, prefix+"db/2026-01-02/030405.tar.zst", key)
			store, err := pools.Get("second")
			require.NoError(t, err)
			require.NoError(t, store.Store(ctx, key, strings.NewReader("backup")))
			require.NoError(t, store.Store(ctx, "other/sw6-sql/db/2026-01-02/030405.tar.zst", strings.NewReader("other")))
			files, err := m.ListBackups(ctx, "sw6-sql")
			require.NoError(t, err)
			require.Len(t, files, 1)
			require.Equal(t, key, files[0].Key)
			reader, err := m.GetBackup(ctx, "sw6-sql", key)
			require.NoError(t, err)
			data, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.NoError(t, reader.Close())
			require.Equal(t, "backup", string(data))
			// Old keys still select the correct pool after opting in.
			oldStore, err := m.getStorageForBackupKey(cfg, "sw6-sql/db/2025-01-02/030405.tar.zst")
			require.NoError(t, err)
			require.Same(t, store, oldStore)
			require.NoError(t, m.DeleteBackup(ctx, "sw6-sql", key))
			files, err = m.ListBackups(ctx, "sw6-sql")
			require.NoError(t, err)
			require.Empty(t, files)
		})
	}
}
