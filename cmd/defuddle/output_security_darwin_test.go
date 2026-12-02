package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestOutputReplacementDarwinACL(t *testing.T) {
	for _, inherit := range []bool{false, true} {
		name := "destination ACL"
		if inherit {
			name = "remove broader inherited ACL"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "article")
			require.NoError(t, os.WriteFile(path, []byte("old"), 0755))
			var attrPath, rule string
			if inherit {
				attrPath, rule = dir, "everyone allow read,readattr,file_inherit"
			} else {
				attrPath, rule = path, "everyone deny execute"
			}
			output, err := exec.Command("/bin/chmod", "+a", rule, attrPath).CombinedOutput()
			require.NoError(t, err, "%s", output)
			acl := func(p string) string {
				output, err := exec.Command("/bin/ls", "-lde", p).Output()
				require.NoError(t, err)
				_, entries, _ := strings.Cut(string(output), "\n")
				return entries
			}
			before := acl(path)
			if inherit {
				probe, err := os.CreateTemp(dir, "acl-probe")
				require.NoError(t, err)
				require.NoError(t, probe.Close())
				require.Contains(t, acl(probe.Name()), "allow read")
				require.Empty(t, before)
			} else {
				require.Contains(t, before, "deny execute")
			}
			var old, now unix.Stat_t
			require.NoError(t, unix.Stat(path, &old))
			require.NoError(t, writeOutput(path, "new content"))
			b, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, "new content", string(b))
			require.Equal(t, before, acl(path))
			require.NoError(t, unix.Stat(path, &now))
			require.Equal(t, old.Uid, now.Uid)
			require.Equal(t, old.Gid, now.Gid)
			require.Equal(t, old.Mode, now.Mode)
		})
	}
}

type outputPolicyChangeReader struct {
	change func()
	reader *strings.Reader
}

func (r *outputPolicyChangeReader) Read(p []byte) (int, error) {
	if r.change != nil {
		r.change()
		r.change = nil
	}
	return r.reader.Read(p)
}

func TestOutputReplacementRechecksDarwinPolicyBeforeRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "article")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0644))
	change := func() {
		require.NoError(t, os.Chmod(path, 0600))
		out, err := exec.Command("/bin/chmod", "+a", "everyone deny execute", path).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}
	require.NoError(t, replaceOutput(path, &outputPolicyChangeReader{change, strings.NewReader("new")}))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	out, err := exec.Command("/bin/ls", "-lde", path).Output()
	require.NoError(t, err)
	require.Contains(t, string(out), "deny execute")
}
