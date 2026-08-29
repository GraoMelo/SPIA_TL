package gen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Expect struct {
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Original string `json:"original,omitempty"`
	Witness  string `json:"witness,omitempty"`
	WantSHA  string `json:"want_sha256,omitempty"`
}

type GroundTruth struct {
	Seed   int64    `json:"seed"`
	Tiny   bool     `json:"tiny"`
	Expect []Expect `json:"expect"`
	Noise  []Expect `json:"noise"`
}

type gapPlan struct {
	referenced   int
	journal      int
	logCleared   int
	massRename   int
	hashMismatch int
	temporalHole int
	noise        int
}

func gapFileCount() int {
	if TinyRequested() || !FullRequested() {
		return 48
	}
	return 500
}

func planFor(tiny bool) gapPlan {
	if tiny {
		return gapPlan{2, 2, 1, 3, 1, 1, 2}
	}
	return gapPlan{40, 40, 10, 200, 15, 8, 30}
}

func writeGap(seed int64, out string) error {
	tiny := TinyRequested() || !FullRequested()
	n := gapFileCount()
	if err := emitFiles(out, seed, n, false); err != nil {
		return err
	}
	files, err := listRelFiles(out)
	if err != nil {
		return err
	}
	files = contentFiles(files)
	gt, err := applyGapPlan(out, seed, files, planFor(tiny))
	if err != nil {
		return err
	}
	gt.Seed = seed
	gt.Tiny = tiny
	if err := writeJSON(filepath.Join(out, "ground-truth.json"), gt); err != nil {
		return err
	}
	m := Manifest{Kind: KindGap, Seed: seed, Files: n, Tiny: tiny}
	if tiny {
		m.TinyReason = tinyReason(KindA)
	}
	return writeJSON(filepath.Join(out, "MANIFEST.json"), m)
}

func contentFiles(files []string) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		base := filepath.Base(f)
		if base == "MANIFEST.json" || base == "ground-truth.json" {
			continue
		}
		out = append(out, f)
	}
	return out
}

func applyGapPlan(root string, seed int64, files []string, plan gapPlan) (GroundTruth, error) {
	need := plan.referenced + plan.journal + plan.logCleared + plan.massRename + plan.hashMismatch + plan.temporalHole
	if len(files) < need {
		return GroundTruth{}, fmt.Errorf("gen: need %d content files for gap plan, have %d", need, len(files))
	}
	var gt GroundTruth
	i := 0
	take := func(k int) []string {
		s := files[i : i+k]
		i += k
		return s
	}
	steps := []struct {
		n  int
		fn func(string, int64, []string) ([]Expect, error)
	}{
		{plan.referenced, injectReferencedMissing},
		{plan.journal, injectJournalOrphan},
		{plan.logCleared, injectLogCleared},
		{plan.massRename, injectMassRename},
		{plan.hashMismatch, injectHashMismatch},
		{plan.temporalHole, injectTemporalHole},
	}
	for _, st := range steps {
		got, err := st.fn(root, seed, take(st.n))
		if err != nil {
			return GroundTruth{}, err
		}
		gt.Expect = append(gt.Expect, got...)
	}
	noise, err := injectNoise(root, seed, plan.noise)
	if err != nil {
		return GroundTruth{}, err
	}
	gt.Noise = noise
	return gt, nil
}

func injectReferencedMissing(root string, seed int64, paths []string) ([]Expect, error) {
	out := make([]Expect, 0, len(paths))
	for i, rel := range paths {
		witness := fmt.Sprintf("refs/cite-%05d.txt", i)
		body := fmt.Sprintf("seed=%d SEE %s\n", seed, rel)
		if err := writeFile(join(root, witness), body, fileMTime(seed, i)); err != nil {
			return nil, err
		}
		if err := os.Remove(join(root, rel)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "referenced_missing", Path: rel, Witness: witness})
	}
	return out, nil
}

func injectJournalOrphan(root string, seed int64, paths []string) ([]Expect, error) {
	var b strings.Builder
	out := make([]Expect, 0, len(paths))
	for _, rel := range paths {
		fmt.Fprintf(&b, "ORPHAN path=%s seed=%d\n", rel, seed)
		if err := os.Remove(join(root, rel)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "journal_orphan", Path: rel, Witness: "journal/mft.log"})
	}
	if err := writeFile(join(root, "journal/mft.log"), b.String(), fileMTime(seed, 0)); err != nil {
		return nil, err
	}
	return out, nil
}

func injectLogCleared(root string, seed int64, paths []string) ([]Expect, error) {
	out := make([]Expect, 0, len(paths))
	for i, rel := range paths {
		body := fmt.Sprintf("seed=%d\nEvent 1102 The audit log was cleared.\n", seed)
		if err := writeFile(join(root, rel), body, fileMTime(seed, i)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "log_cleared", Path: rel})
	}
	return out, nil
}

func injectMassRename(root string, seed int64, paths []string) ([]Expect, error) {
	out := make([]Expect, 0, len(paths))
	var b strings.Builder
	base := time.Unix(1_700_000_000+seed, 0).UTC()
	for i, rel := range paths {
		next := rel + ".encrypted"
		if err := os.Rename(join(root, rel), join(root, next)); err != nil {
			return nil, err
		}
		// Cluster all renames within 90s so the mass_rename burst is detected.
		when := base.Add(time.Duration(i%90) * time.Second)
		fmt.Fprintf(&b, "RENAME when=%s old=%s new=%s ext=encrypted\n", when.Format(time.RFC3339), rel, next)
		out = append(out, Expect{Kind: "mass_rename", Path: next, Original: rel})
	}
	if err := writeFile(join(root, "journal/rename.log"), b.String(), base); err != nil {
		return nil, err
	}
	return out, nil
}

func injectHashMismatch(root string, seed int64, paths []string) ([]Expect, error) {
	out := make([]Expect, 0, len(paths))
	for i, rel := range paths {
		p := join(root, rel)
		orig, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		want := SHA256Bytes(orig)
		body := fmt.Sprintf("TAMPERED seed=%d i=%d was=%s\n", seed, i, want)
		if err := writeFile(p, body, fileMTime(seed, i)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "hash_mismatch", Path: rel, WantSHA: want})
	}
	return out, nil
}

func injectTemporalHole(root string, seed int64, paths []string) ([]Expect, error) {
	out := make([]Expect, 0, len(paths))
	for i, rel := range paths {
		body := fmt.Sprintf("2026-01-01T00:00:00Z e1 seed=%d\n2026-01-01T01:00:00Z e2\nHOLE duration=7h\n2026-01-01T08:00:00Z e3\n", seed)
		if err := writeFile(join(root, rel), body, fileMTime(seed, i)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "temporal_hole", Path: rel})
	}
	return out, nil
}

func injectNoise(root string, seed int64, n int) ([]Expect, error) {
	out := make([]Expect, 0, n)
	for i := 0; i < n; i++ {
		cited := fmt.Sprintf("out-of-scope/abs-%05d.bin", i)
		witness := fmt.Sprintf("refs/noise-%05d.txt", i)
		body := fmt.Sprintf("seed=%d legitimately absent %s\n", seed, cited)
		if err := writeFile(join(root, witness), body, fileMTime(seed, i)); err != nil {
			return nil, err
		}
		out = append(out, Expect{Kind: "out_of_scope", Path: cited, Witness: witness})
	}
	return out, nil
}

func CheckGroundTruth(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, "ground-truth.json"))
	if err != nil {
		return err
	}
	var gt GroundTruth
	if err := json.Unmarshal(raw, &gt); err != nil {
		return err
	}
	var errs []string
	for _, e := range gt.Expect {
		if err := verifyExpect(root, e); err != nil {
			errs = append(errs, err.Error())
		}
	}
	for _, e := range gt.Noise {
		if _, err := os.Stat(join(root, e.Path)); err == nil {
			errs = append(errs, "noise path "+e.Path+" exists in corpus")
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(errs, "; "))
}

type expectCheck func(root string, e Expect) error

var expectChecks = map[string]expectCheck{
	"referenced_missing": checkMissingWithWitness,
	"journal_orphan":     checkMissingWithWitness,
	"log_cleared":        checkContains("1102", "log_cleared missing 1102"),
	"mass_rename":        checkMassRename,
	"hash_mismatch":      checkHashMismatch,
	"temporal_hole":      checkContains("HOLE", "temporal_hole missing HOLE"),
}

func verifyExpect(root string, e Expect) error {
	fn, ok := expectChecks[e.Kind]
	if !ok {
		return fmt.Errorf("unknown expect kind %q", e.Kind)
	}
	return fn(root, e)
}

func checkMissingWithWitness(root string, e Expect) error {
	if _, err := os.Stat(join(root, e.Path)); err == nil {
		return fmt.Errorf("%s %s still present", e.Kind, e.Path)
	}
	if e.Witness == "" {
		return nil
	}
	if _, err := os.Stat(join(root, e.Witness)); err != nil {
		return fmt.Errorf("%s witness missing: %s", e.Kind, e.Witness)
	}
	return nil
}

func checkContains(marker, failPrefix string) expectCheck {
	return func(root string, e Expect) error {
		b, err := os.ReadFile(join(root, e.Path))
		if err != nil {
			return err
		}
		if !bytes.Contains(b, []byte(marker)) {
			return fmt.Errorf("%s: %s", failPrefix, e.Path)
		}
		return nil
	}
}

func checkMassRename(root string, e Expect) error {
	if _, err := os.Stat(join(root, e.Original)); err == nil {
		return fmt.Errorf("mass_rename original still present: %s", e.Original)
	}
	if _, err := os.Stat(join(root, e.Path)); err != nil {
		return fmt.Errorf("mass_rename target missing: %s", e.Path)
	}
	return nil
}

func checkHashMismatch(root string, e Expect) error {
	b, err := os.ReadFile(join(root, e.Path))
	if err != nil {
		return err
	}
	if SHA256Bytes(b) == e.WantSHA {
		return fmt.Errorf("hash_mismatch not tampered: %s", e.Path)
	}
	return nil
}

func listRelFiles(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

func join(root, rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}
