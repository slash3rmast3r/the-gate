package protections

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tarGz builds a gzipped tar from the given name/content pairs.
func tarGz(t *testing.T, entries map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range entries {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header %q: %v", name, err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("write body %q: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return bytes.NewReader(buf.Bytes())
}

// The auto-update loop resolves the CRS version at runtime. When the pin file
// is unreachable it falls back to a constant and reinstalls it on every cycle,
// so a stale constant quietly downgrades the rule set — which is exactly what
// happened once the repo moved to v4.32.0 while the container still read the
// built-in value.
func TestDefaultCRSVersionMatchesThePinFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "crs-version.txt"))
	if err != nil {
		t.Fatalf("read crs-version.txt: %v", err)
	}
	pinned := strings.TrimSpace(string(b))
	if pinned != defaultCRS {
		t.Errorf("defaultCRS = %q, crs-version.txt = %q; a container that cannot read the file would install %q and undo the bump",
			defaultCRS, pinned, defaultCRS)
	}
}

func TestCRSVersionSourceReadsTheCorazaDir(t *testing.T) {
	dir := t.TempDir()
	corazaDir := filepath.Join(dir, "coraza")
	if err := os.MkdirAll(corazaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The compose stack mounts the pin next to the Coraza directory.
	if err := os.WriteFile(filepath.Join(dir, "crs-version.txt"), []byte("v9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GATE_CORAZA_DIR", corazaDir)

	version, source := CRSVersionSource()
	if version != "v9.9.9" {
		t.Errorf("version = %q, want v9.9.9 (read from %s)", version, source)
	}
	if source == "built-in fallback" {
		t.Error("fell back to the constant despite a readable pin file")
	}
}

func TestCRSVersionSourceReportsTheFallback(t *testing.T) {
	t.Setenv("GATE_CORAZA_DIR", t.TempDir())
	// Run from a directory with no pin file anywhere on the search path.
	t.Chdir(t.TempDir())

	version, source := CRSVersionSource()
	if version != defaultCRS {
		t.Errorf("version = %q, want the fallback %q", version, defaultCRS)
	}
	if source != "built-in fallback" {
		t.Errorf("source = %q, want it reported as the fallback so the audit trail shows it", source)
	}
}

func TestUntarGzExtractsRegularFiles(t *testing.T) {
	dest := t.TempDir()
	src := tarGz(t, map[string]string{
		"crs/rules/REQUEST-901-INIT.conf": "SecRuleEngine On",
		"crs/crs-setup.conf.example":      "# setup",
	})

	if err := untarGz(src, dest); err != nil {
		t.Fatalf("untarGz: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dest, "crs", "rules", "REQUEST-901-INIT.conf"))
	if err != nil {
		t.Fatalf("read extracted file: %v", err)
	}
	if string(got) != "SecRuleEngine On" {
		t.Errorf("content = %q, want %q", got, "SecRuleEngine On")
	}
}

// A hostile archive must not be able to write outside the destination, which
// is how a CRS update could otherwise overwrite arbitrary files.
func TestUntarGzRejectsPathTraversal(t *testing.T) {
	for _, name := range []string{
		"../escaped.conf",
		"crs/../../escaped.conf",
		"/absolute.conf",
	} {
		t.Run(name, func(t *testing.T) {
			dest := t.TempDir()
			outside := filepath.Join(filepath.Dir(dest), "escaped.conf")
			_ = os.Remove(outside)

			err := untarGz(tarGz(t, map[string]string{name: "pwned"}), dest)
			if err == nil {
				// An absolute path is cleaned into dest by filepath.Join, so it
				// is contained rather than rejected; what matters is that
				// nothing lands outside.
				if _, statErr := os.Stat(outside); statErr == nil {
					t.Fatalf("entry %q escaped the destination", name)
				}
				return
			}
			if !strings.Contains(err.Error(), "invalid tar path") {
				t.Fatalf("err = %v, want invalid tar path", err)
			}
			if _, statErr := os.Stat(outside); statErr == nil {
				t.Fatalf("entry %q was written outside the destination", name)
			}
		})
	}
}

// The archive is fetched over the network, so its expanded size has to be
// bounded: the header size cannot be trusted to match the payload.
func TestUntarGzStopsAtSizeLimit(t *testing.T) {
	original := maxExtractedBytes
	maxExtractedBytes = 1024
	defer func() { maxExtractedBytes = original }()

	dest := t.TempDir()
	src := tarGz(t, map[string]string{
		"crs/huge.conf": strings.Repeat("A", 4096),
	})

	err := untarGz(src, dest)
	if err == nil {
		t.Fatal("untarGz accepted an archive past the size limit")
	}
	if !strings.Contains(err.Error(), "expands beyond") {
		t.Fatalf("err = %v, want expands beyond", err)
	}
}

func TestUntarGzAllowsArchiveWithinLimit(t *testing.T) {
	original := maxExtractedBytes
	maxExtractedBytes = 4096
	defer func() { maxExtractedBytes = original }()

	dest := t.TempDir()
	src := tarGz(t, map[string]string{"crs/small.conf": strings.Repeat("A", 1024)})

	if err := untarGz(src, dest); err != nil {
		t.Fatalf("untarGz rejected an archive within the limit: %v", err)
	}
}
