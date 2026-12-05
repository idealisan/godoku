package adapters

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// The section-edit revision must come from the page being rendered, not from
// a field on the shared renderer that concurrent requests would overwrite.
func TestWiringSectionRevisionIsPerRequest(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// The parser discards section-edit markers that start at position <= 1,
	// so keep some prose before the heading.
	const text = "intro\n\n==== Heading ====\ntext"
	timestamps := []int64{1700000000, 1700000001, 1700000002}
	for i, ts := range timestamps {
		id := wiki.PageID(fmt.Sprintf("wiki:page%d", i))
		if err := store.WritePage(ctx, id, text, wiki.PageEdit{Timestamp: ts}); err != nil {
			t.Fatal(err)
		}
	}
	r := &ParserRenderer{Site: site.Default(), Store: store, WithTOC: true}

	var wg sync.WaitGroup
	errs := make(chan string, len(timestamps)*4)
	for round := 0; round < 4; round++ {
		for i, ts := range timestamps {
			wg.Add(1)
			go func(i int, ts int64) {
				defer wg.Done()
				id := wiki.PageID(fmt.Sprintf("wiki:page%d", i))
				page, err := r.Render(ctx, wiki.RenderContext{
					PageID:  id,
					BaseURL: "/",
					SiteURL: "http://localhost/",
				}, text)
				if err != nil {
					errs <- fmt.Sprintf("%s: %v", id, err)
					return
				}
				info, err := store.PageInfo(ctx, id)
				if err != nil {
					errs <- fmt.Sprintf("%s: %v", id, err)
					return
				}
				want := `name="rev" value="` + strconv.FormatInt(info.ModTime, 10) + `"`
				if !strings.Contains(page.Body, want) {
					errs <- fmt.Sprintf("%s: body missing %q: %s", id, want, page.Body)
				}
			}(i, ts)
		}
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}

func TestWiringParserUsesSiteSalt(t *testing.T) {
	cfg := site.Default()
	cfg.DataDir = t.TempDir()
	cfg.SecuritySalt = "shared-salt"
	p := ParserConfig(cfg, wiki.DefaultRenderContext())
	if p.MediaSalt != "shared-salt" {
		t.Errorf("parser MediaSalt = %q, want shared-salt", p.MediaSalt)
	}
	rc := wiki.DefaultRenderContext()
	rc.MediaSalt = "request-salt"
	p = ParserConfig(cfg, rc)
	if p.MediaSalt != "request-salt" {
		t.Errorf("request MediaSalt = %q, want request-salt", p.MediaSalt)
	}
}
