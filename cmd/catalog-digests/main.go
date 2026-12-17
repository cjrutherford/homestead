// Command catalog-digests pins every pulled image in the curated catalog
// to the registry digest its tag points at (ADR-068). It rewrites each
// manifest's `image:` and `gpuimages:` values in place as
// `repository:tag@sha256:<digest>`, keeping comments and layout. It needs
// network access. An image the registry cannot resolve is reported and
// left as it was, so manifest validation keeps failing for it; nothing is
// ever invented. Review the resulting diff like any manifest change.
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"homestead/internal/craft"
	"homestead/internal/imageref"
	"homestead/internal/update"
)

func main() {
	dir := flag.String("catalog", "catalog", "catalog directory")
	flag.Parse()
	failed, err := run(*dir, update.RegistryResolver{HTTP: &http.Client{Timeout: 30 * time.Second}}, os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "catalog-digests:", err)
		os.Exit(1)
	}
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "catalog-digests: %d image(s) could not be resolved and were left unpinned\n", failed)
		os.Exit(2)
	}
}

// run pins every manifest under dir and returns how many images failed.
func run(dir string, resolver update.DigestResolver, stdout, stderr interface{ Write([]byte) (int, error) }) (int, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, fmt.Errorf("no manifests in %s", dir)
	}
	cache := map[string]string{}
	failed := 0
	for _, file := range files {
		n, err := pinFile(file, resolver, cache, stdout, stderr)
		if err != nil {
			return failed, fmt.Errorf("%s: %w", file, err)
		}
		failed += n
	}
	return failed, nil
}

// imageNodes lists the scalar nodes naming pulled images: each service's
// image and each gpuimages value.
func imageNodes(doc *yaml.Node) []*yaml.Node {
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	var out []*yaml.Node
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "services" || root.Content[i+1].Kind != yaml.SequenceNode {
			continue
		}
		for _, service := range root.Content[i+1].Content {
			for j := 0; j+1 < len(service.Content); j += 2 {
				key, value := service.Content[j].Value, service.Content[j+1]
				switch {
				case key == "image" && value.Kind == yaml.ScalarNode:
					out = append(out, value)
				case key == "gpuimages" && value.Kind == yaml.MappingNode:
					for k := 1; k < len(value.Content); k += 2 {
						out = append(out, value.Content[k])
					}
				}
			}
		}
	}
	return out
}

func pinFile(path string, resolver update.DigestResolver, cache map[string]string, stdout, stderr interface{ Write([]byte) (int, error) }) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return 0, err
	}
	lines := strings.Split(string(raw), "\n")
	failed, changed := 0, false
	for _, node := range imageNodes(&doc) {
		old := node.Value
		if _, _, local := craft.ParseRef(old); local {
			continue
		}
		ref, err := imageref.Parse(old)
		if err != nil || ref.Tag == "" {
			fmt.Fprintf(stderr, "FAIL %s: %s: not a tagged image reference\n", filepath.Base(path), old)
			failed++
			continue
		}
		bare := ref.WithTag(ref.Tag).String()
		digest, ok := cache[bare]
		if !ok {
			digest, err = resolver.ResolveDigest(bare)
			if err != nil {
				fmt.Fprintf(stderr, "FAIL %s: %s: %v\n", filepath.Base(path), old, err)
				failed++
				continue
			}
			cache[bare] = digest
		}
		pinned := ref.WithDigest(digest).String()
		if pinned == old {
			continue
		}
		at := node.Line - 1
		if at < 0 || at >= len(lines) || !strings.Contains(lines[at], old) {
			return failed, fmt.Errorf("line %d: cannot find %q to rewrite", node.Line, old)
		}
		lines[at] = strings.Replace(lines[at], old, pinned, 1)
		changed = true
		fmt.Fprintf(stdout, "%s: %s -> %s\n", filepath.Base(path), old, pinned)
	}
	if changed {
		info, err := os.Stat(path)
		if err != nil {
			return failed, err
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), info.Mode().Perm()); err != nil {
			return failed, err
		}
	}
	return failed, nil
}
