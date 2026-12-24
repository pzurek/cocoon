package server

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestConsentRepoTable(t *testing.T) {
	s := newTestServer(t)
	sets := &publishedSets{}
	events := repoPerm("com.example.calendar.event")
	events.Action = []string{"create"}
	sets.publish("com.example.calendar.auth", events)
	s.scopeResolver = sets

	for _, tc := range []struct {
		scope     string
		rows      []string
		sensitive bool
	}{
		{"repo:app.bsky.feed.post?action=update", []string{"Posts – ✓ –"}, false},
		{"repo:app.bsky.feed.post", []string{"Posts ✓ ✓ ✓"}, false},
		{"account:repo repo:app.bsky.feed.post?action=create", []string{"Posts ✓ – –"}, false},
		{
			"repo?collection=app.bsky.graph.follow&collection=app.bsky.feed.repost&collection=app.bsky.graph.block&collection=app.bsky.actor.profile&action=create",
			[]string{"Profile ✓ – –", "Reposts ✓ – –", "Blocks ✓ – –", "Follows ✓ – –"}, false,
		},
		{"include:com.example.calendar.auth", []string{"com.example.calendar.event ✓ – –"}, false},
		{
			"include:com.example.calendar.auth repo:com.example.calendar.event?action=delete",
			[]string{"com.example.calendar.event ✓ – ✓"}, false,
		},
		{
			"repo:app.bsky.feed.post?action=update repo:app.bsky.feed.post?action=create repo:app.bsky.feed.like?action=delete",
			[]string{"Likes – – ✓", "Posts ✓ ✓ –"}, false,
		},
		{"repo:*?action=create", []string{"Any type ✓ – –"}, true},
		{
			"repo?collection=app.bsky.feed.post&collection=app.bsky.feed.like&action=delete repo:*?action=create",
			[]string{"All other types ✓ – –", "Likes ✓ – ✓", "Posts ✓ – ✓"}, true,
		},
		{
			"repo?collection=%2A&action=update repo:app.bsky.feed.post?action=create",
			[]string{"All other types – ✓ –", "Posts ✓ ✓ –"}, true,
		},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			raw, perms := s.consentScopes(t.Context(), "atproto "+tc.scope, "did:plc:alice")
			page := renderWithProductionRenderer(t, "authorize.html", map[string]any{
				"Permissions": perms, "Scopes": raw, "HasLoginHint": true,
				"AppName": "Calendar", "Handle": "alice.example",
			})
			doc, err := html.Parse(strings.NewReader(page))
			if err != nil {
				t.Fatal(err)
			}
			var rows []string
			for n := range doc.Descendants() {
				if n.Type != html.ElementNode || n.Data != "tr" {
					continue
				}
				var cells []string
				for cell := range n.ChildNodes() {
					if cell.Type != html.ElementNode {
						continue
					}
					var text strings.Builder
					for child := range cell.Descendants() {
						if child.Type == html.TextNode {
							text.WriteString(child.Data)
						}
					}
					value := strings.TrimSpace(text.String())
					if cell.Data == "td" {
						value = map[string]string{"✓Allowed": "✓", "–Not allowed": "–"}[value]
					}
					cells = append(cells, value)
				}
				rows = append(rows, strings.Join(cells, " "))
			}
			want := append([]string{"Data Create Update Delete"}, tc.rows...)
			if !slices.Equal(rows, want) {
				t.Errorf("permission table = %q, want %q", rows, want)
			}
			for _, p := range perms {
				if len(p.Records) > 0 && p.Sensitive != tc.sensitive {
					t.Error("only all-collection access should carry a warning")
				}
			}
		})
	}
}

func TestConsentRepoActionsMatchEnforcement(t *testing.T) {
	var s Server
	for _, tc := range []struct {
		scope string
		rows  int
	}{
		{"repo:com.example.event?action=delete repo:*?action=update", 2},
		{"repo:*?action=create&action=delete repo:com.example.event?action=update", 2},
		{"repo:com.example.event?action=create repo:com.example.event?action=delete", 1},
	} {
		ctx := ctxWithScopes(strings.Fields(tc.scope))
		perms := describeScopes(tc.scope)
		if len(perms) != 1 || len(perms[0].Records) != tc.rows {
			t.Fatalf("%q: expected %d rows, got %+v", tc.scope, tc.rows, perms)
		}
		for _, row := range perms[0].Records {
			collection := row.Name
			if collection == "All other types" {
				collection = "com.example.other"
			}
			for action, shown := range map[string]bool{"create": row.Create, "update": row.Update, "delete": row.Delete} {
				if shown != s.hasRepoScope(ctx, collection, action) {
					t.Errorf("%q: consent shows %s %s = %t, contrary to enforcement", tc.scope, action, collection, shown)
				}
			}
		}
	}
}

func TestConsentUnrestrictedRepo(t *testing.T) {
	for _, tc := range []struct{ scope, warning string }{
		{"repo:*?action=delete repo:app.bsky.feed.post repo:*?action=create&action=update", "Create, update and delete all kinds of public records"},
		{"account:repo?action=manage repo:app.bsky.feed.post?action=create", "Replace all your public records"},
		{"account?attr=repo&action=read&action=manage", "Replace all your public records"},
		{"transition:generic repo:*", "create, update and delete"},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			raw := strings.Fields(tc.scope)
			page := renderWithProductionRenderer(t, "authorize.html", map[string]any{
				"Permissions": describeScopes(tc.scope), "Scopes": raw, "HasLoginHint": true,
				"AppName": "Calendar", "Handle": "alice.example",
			})
			if strings.Count(page, "perm-sensitive") != 1 || !strings.Contains(page, tc.warning) || strings.Contains(page, "<table") {
				t.Errorf("expected one warning for unrestricted access: %q", tc.warning)
			}
			for _, scope := range raw {
				if !strings.Contains(html.UnescapeString(page), "<code>"+scope+"</code>") {
					t.Errorf("missing requested scope %q", scope)
				}
			}
		})
	}
}
