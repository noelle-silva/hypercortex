package guides

import (
	"io/fs"
	"strings"
	"testing"
)

func TestCatalogIntegrityAndNoOrphanFiles(t *testing.T) {
	entries := List()
	if len(entries) == 0 {
		t.Fatal("catalog must not be empty")
	}

	seenNames := map[string]bool{}
	registeredFiles := map[string]bool{}

	for _, item := range catalog {
		name := strings.TrimSpace(item.entry.Name)
		if name == "" || name == "list" || name == "help" {
			t.Fatalf("invalid guide name %q", item.entry.Name)
		}
		lower := strings.ToLower(name)
		if seenNames[lower] {
			t.Fatalf("duplicate guide name %q", name)
		}
		seenNames[lower] = true

		if strings.TrimSpace(item.entry.Title) == "" {
			t.Fatalf("guide %q missing title", name)
		}
		if strings.TrimSpace(item.entry.Summary) == "" {
			t.Fatalf("guide %q missing summary", name)
		}
		if strings.TrimSpace(item.entry.When) == "" {
			t.Fatalf("guide %q missing when", name)
		}

		registeredFiles[item.file] = true
		doc, ok := Get(name)
		if !ok {
			t.Fatalf("Get(%q) returned ok=false", name)
		}
		if strings.TrimSpace(doc.Content) == "" {
			t.Fatalf("guide %q content is empty", name)
		}
		if strings.Contains(doc.Content, "\r\n") {
			t.Fatalf("guide %q content should normalize CRLF to LF", name)
		}
		// 大小写不敏感查找。
		docUpper, ok := Get(strings.ToUpper(name))
		if !ok || docUpper.Name != doc.Name {
			t.Fatalf("Get(%q) case-insensitive failed", strings.ToUpper(name))
		}
	}

	// 确保嵌入目录内没有遗漏登记的 .md 文件。
	err := fs.WalkDir(guideFiles, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		if !registeredFiles[path] {
			t.Fatalf("embedded markdown file %q is not registered in catalog", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded guides: %v", err)
	}

	if _, ok := Get("nonexistent"); ok {
		t.Fatal("expected nonexistent guide to return false")
	}
}
