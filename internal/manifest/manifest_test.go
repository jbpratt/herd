package manifest

import (
	"testing"
	"testing/fstest"
)

func TestLoad(t *testing.T) {
	repo := fstest.MapFS{
		"herds/web.yaml": &fstest.MapFile{Data: []byte(`apiVersion: v1alpha1
kind: Herd
name: web-stack
quadlets:
  - nginx.container
  - nginx.volume
`)},
		"herds/db.yaml": &fstest.MapFile{Data: []byte(`apiVersion: v1alpha1
kind: Herd
name: database
quadlets:
  - postgres.container
  - pg-data.volume
`)},
		"herds/monitoring.yaml": &fstest.MapFile{Data: []byte(`apiVersion: v1alpha1
kind: Herd
name: monitoring
quadlets:
  - node-exporter.container
`)},
	}

	t.Run("single herd", func(t *testing.T) {
		herds, err := Load(repo, []string{"web-stack"})
		if err != nil {
			t.Fatal(err)
		}
		if len(herds) != 1 {
			t.Fatalf("got %d herds, want 1", len(herds))
		}
		if herds[0].Name != "web-stack" {
			t.Fatalf("got name %q, want web-stack", herds[0].Name)
		}
		if len(herds[0].Quadlets) != 2 {
			t.Fatalf("got %d quadlets, want 2", len(herds[0].Quadlets))
		}
	})

	t.Run("multiple herds", func(t *testing.T) {
		herds, err := Load(repo, []string{"web-stack", "monitoring"})
		if err != nil {
			t.Fatal(err)
		}
		if len(herds) != 2 {
			t.Fatalf("got %d herds, want 2", len(herds))
		}
	})

	t.Run("missing herd", func(t *testing.T) {
		_, err := Load(repo, []string{"nonexistent"})
		if err == nil {
			t.Fatal("expected error for missing herd")
		}
	})

	t.Run("invalid YAML", func(t *testing.T) {
		badRepo := fstest.MapFS{
			"herds/bad.yaml": &fstest.MapFile{Data: []byte("not: valid: yaml: [[[")},
		}
		_, err := Load(badRepo, []string{"anything"})
		if err == nil {
			t.Fatal("expected error for invalid YAML")
		}
	})

	t.Run("wrong kind", func(t *testing.T) {
		badRepo := fstest.MapFS{
			"herds/wrong.yaml": &fstest.MapFile{Data: []byte("apiVersion: v1alpha1\nkind: NotAHerd\nname: oops\nquadlets: []\n")},
		}
		_, err := Load(badRepo, []string{"oops"})
		if err == nil {
			t.Fatal("expected error for wrong kind")
		}
	})
}

func TestCollectQuadlets(t *testing.T) {
	herds := []Herd{
		{Name: "web", Quadlets: []string{"nginx.container", "nginx.volume"}},
		{Name: "mon", Quadlets: []string{"node-exporter.container"}},
	}

	result := CollectQuadlets(herds)
	if len(result) != 2 {
		t.Fatalf("got %d herds, want 2", len(result))
	}
	if len(result["web"]) != 2 {
		t.Fatalf("got %d quadlets for web, want 2", len(result["web"]))
	}
	if len(result["mon"]) != 1 {
		t.Fatalf("got %d quadlets for mon, want 1", len(result["mon"]))
	}
}
