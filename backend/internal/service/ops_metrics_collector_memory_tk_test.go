package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadCgroupMemoryWorkingSetV2SubtractsInactiveFile(t *testing.T) {
	root := t.TempDir()
	// Mirror live cn-prod app-b container readings where 2.3 GiB page cache
	// inflated raw memory.current to 89.8% while actual working set was 14.3%.
	require.NoError(t, os.WriteFile(filepath.Join(root, "memory.current"), []byte("2894123008\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "memory.max"), []byte("3221225472\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "memory.stat"), []byte("anon 236437504\nfile 2445860864\ninactive_file 2433822720\nactive_file 12038144\n"), 0o600))

	used, total, ok := readCgroupMemoryWorkingSetFromRoot(root)
	require.True(t, ok)
	require.Equal(t, uint64(460300288), used)
	require.Equal(t, uint64(3221225472), total)

	usedMB, totalMB, pct := resolveMemoryStats(used, total, ok, nil)
	require.NotNil(t, usedMB)
	require.NotNil(t, totalMB)
	require.NotNil(t, pct)
	require.Equal(t, int64(438), *usedMB)
	require.Equal(t, int64(3072), *totalMB)
	require.InDelta(t, 14.3, *pct, 0.05)
}

func TestReadCgroupMemoryWorkingSetV1SubtractsTotalInactiveFile(t *testing.T) {
	root := t.TempDir()
	v1Dir := filepath.Join(root, "memory")
	require.NoError(t, os.MkdirAll(v1Dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(v1Dir, "memory.usage_in_bytes"), []byte("1073741824\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(v1Dir, "memory.limit_in_bytes"), []byte("2147483648\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(v1Dir, "memory.stat"), []byte("inactive_file 134217728\ntotal_inactive_file 536870912\n"), 0o600))

	used, total, ok := readCgroupMemoryWorkingSetFromRoot(root)
	require.True(t, ok)
	require.Equal(t, uint64(536870912), used)
	require.Equal(t, uint64(2147483648), total)
}

func TestReadCgroupMemoryWorkingSetEdgeCases(t *testing.T) {
	t.Run("v2 without stat falls back to memory.current", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "memory.current"), []byte("536870912\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "memory.max"), []byte("max\n"), 0o600))

		used, total, ok := readCgroupMemoryWorkingSetFromRoot(root)
		require.True(t, ok)
		require.Equal(t, uint64(536870912), used)
		require.Equal(t, uint64(0), total)
	})

	t.Run("reclaimable larger than used clamps to zero", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "memory.current"), []byte("100\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "memory.stat"), []byte("inactive_file 200\n"), 0o600))

		used, _, ok := readCgroupMemoryWorkingSetFromRoot(root)
		require.True(t, ok)
		require.Equal(t, uint64(0), used)
	})

	t.Run("missing cgroup files returns false", func(t *testing.T) {
		used, total, ok := readCgroupMemoryWorkingSetFromRoot(t.TempDir())
		require.False(t, ok)
		require.Equal(t, uint64(0), used)
		require.Equal(t, uint64(0), total)
	})
}
