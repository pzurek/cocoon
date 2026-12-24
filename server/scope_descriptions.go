package server

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/haileyok/cocoon/oauth/scopes"
	"github.com/labstack/echo/v4"
)

// scopePermission summarizes a group of requested scopes on the consent page,
// with the raw scopes kept for anyone who wants to check.
type scopePermission struct {
	Title     string
	Detail    string
	Sensitive bool
	Raw       []string
	Records   []recordPermission
}

type recordPermission struct {
	Name                   string
	Create, Update, Delete bool
}

// NameParts lets the template wrap long collection names at dots.
func (r recordPermission) NameParts() []string {
	return strings.SplitAfter(r.Name, ".")
}

// consentScopes returns the scopes to show on the consent page and their
// descriptions. include: sets are expanded the same way the token endpoint
// expands them, so the page shows what the user is actually granting.
func (s *Server) consentScopes(ctx context.Context, scope, userDid string) ([]string, []scopePermission) {
	expanded := s.expandScopes(ctx, scope, userDid)
	return strings.Fields(expanded), describeScopes(expanded)
}

func describeScopes(scope string) []scopePermission {
	var (
		out          []scopePermission
		repo         []*scopes.Scope
		fullAccess   bool
		repoAccess   []string
		replaceRepo  bool
		rpc          []string
		blob         []string
		account      []string
		status       []string
		ident        []string
		include      []string
		includeNames []string
		other        []string
		// space: grants
		spaces      []string
		spaceTypes  []string
		spaceManage []string
	)
	add := func(p scopePermission) { out = append(out, p) }

	for _, raw := range strings.Fields(scope) {
		sc, err := scopes.Parse(raw)
		if err != nil {
			other = append(other, raw)
			continue
		}
		switch sc.Resource {
		case scopes.ResourceAtproto:
			add(scopePermission{Title: "Know who you are", Detail: "See your handle and DID.", Raw: []string{raw}})
		case scopes.ResourceTransition:
			switch sc.Transition {
			case "generic":
				fullAccess = true
				add(scopePermission{Title: "Full access to your account", Detail: "Read, create, update and delete posts, likes, follows and other public data. Act on your behalf with other services. Does not include direct messages.", Sensitive: true, Raw: []string{raw}})
			case "chat.bsky":
				add(scopePermission{Title: "Your direct messages", Detail: "Read and send Bluesky direct messages.", Sensitive: true, Raw: []string{raw}})
			case "email":
				add(scopePermission{Title: "Your email address", Detail: "See the email address on your account.", Raw: []string{raw}})
			default:
				other = append(other, raw)
			}
		case scopes.ResourceRepo:
			repo = append(repo, sc)
		case scopes.ResourceRPC:
			rpc = append(rpc, raw)
		case scopes.ResourceBlob:
			blob = append(blob, raw)
		case scopes.ResourceAccount:
			if sc.Attr == "repo" {
				repoAccess = append(repoAccess, raw)
				replaceRepo = replaceRepo || sc.AllowsAccount("repo", "manage")
				continue
			}
			if sc.AllowsAccount("status", "manage") {
				status = append(status, raw)
				continue
			}
			account = append(account, raw)
		case scopes.ResourceIdentity:
			ident = append(ident, raw)
		case scopes.ResourceInclude:
			include = append(include, raw)
			includeNames = append(includeNames, sc.Nsid)
		case scopes.ResourceSpace:
			spaces = append(spaces, raw)
			if !slices.Contains(spaceTypes, sc.Space.Type) {
				spaceTypes = append(spaceTypes, sc.Space.Type)
			}
			if sc.Space.Manage != nil {
				spaceManage = append(spaceManage, raw)
			}
		default:
			other = append(other, raw)
		}
	}

	if len(include) > 0 {
		add(scopePermission{
			Title:  "Permissions defined by the app's publisher",
			Detail: "The app asked for these sets of permissions: " + strings.Join(includeNames, ", ") + ". This summary includes the permissions Cocoon could look up.",
			Raw:    include,
		})
	}
	if replaceRepo {
		// An import can replace even records the app can't edit individually.
		add(scopePermission{Title: "Replace all your public records", Detail: "Import a new copy of your data, which can add, change or remove posts, likes, follows and data from other apps.", Sensitive: true, Raw: repoAccess})
	} else if len(repoAccess) > 0 && !fullAccess {
		add(scopePermission{Title: "Read your public records", Raw: repoAccess})
	}
	if len(repo) > 0 && !fullAccess && !replaceRepo {
		add(describeRepoScopes(repo))
	}
	if len(spaces) > 0 {
		kinds := strings.Join(spaceTypes, ", ")
		if slices.Contains(spaceTypes, "*") {
			kinds = "any kind"
		}
		add(scopePermission{Title: "Your private spaces", Detail: "Read and write your data in private spaces (" + kinds + "), which only their members can see.", Raw: spaces})
	}
	if len(spaceManage) > 0 {
		add(scopePermission{Title: "Manage your private spaces", Detail: "Create, change, or delete spaces you own and decide who belongs to them.", Sensitive: true, Raw: spaceManage})
	}
	if len(blob) > 0 {
		add(scopePermission{Title: "Upload media", Detail: "Upload images, video, or other files to your account.", Raw: blob})
	}
	if len(rpc) > 0 {
		add(scopePermission{Title: "Talk to other services as you", Detail: "Make requests on your behalf to other atproto services.", Raw: rpc})
	}
	if len(account) > 0 {
		add(scopePermission{Title: "Manage account settings", Detail: "Access account-level settings such as email or status.", Sensitive: true, Raw: account})
	}
	if len(status) > 0 {
		add(scopePermission{Title: "Deactivate your account", Detail: "Take your account offline. To bring it back you need an app that signs in with your password.", Sensitive: true, Raw: status})
	}
	if len(ident) > 0 {
		add(scopePermission{Title: "Change your identity", Detail: "Change your handle or DID document.", Sensitive: true, Raw: ident})
	}
	if len(other) > 0 {
		add(scopePermission{Title: "Other permissions", Raw: other})
	}
	return out
}

// describeRepoScopes combines grants per collection, including actions on
// all collections regardless of where the wildcard appears in the request.
func describeRepoScopes(repo []*scopes.Scope) scopePermission {
	p := scopePermission{Title: "Change your public data"}
	grants := make(map[string]recordPermission)
	for _, sc := range repo {
		p.Raw = append(p.Raw, sc.Raw)
		create := slices.Contains(sc.Actions, "create")
		update := slices.Contains(sc.Actions, "update")
		remove := slices.Contains(sc.Actions, "delete")
		for _, collection := range sc.Collections {
			g := grants[collection]
			g.Create = g.Create || create
			g.Update = g.Update || update
			g.Delete = g.Delete || remove
			grants[collection] = g
		}
	}

	all, wildcard := grants["*"]
	if wildcard {
		p.Sensitive = true
		p.Detail = "Includes posts, likes, follows and data from other apps."
		if all.Create && all.Update && all.Delete {
			p.Title = "Create, update and delete all kinds of public records"
			return p
		}
	}
	for _, collection := range slices.Sorted(maps.Keys(grants)) {
		row := grants[collection]
		row.Create = row.Create || all.Create
		row.Update = row.Update || all.Update
		row.Delete = row.Delete || all.Delete
		switch collection {
		case "*":
			row.Name = "Any type"
			if len(grants) > 1 {
				row.Name = "All other types"
			}
		case postCollection:
			row.Name = "Posts"
		case profileCollection:
			row.Name = "Profile"
		case "app.bsky.feed.like":
			row.Name = "Likes"
		case "app.bsky.feed.repost":
			row.Name = "Reposts"
		case "app.bsky.graph.follow":
			row.Name = "Follows"
		case "app.bsky.graph.block":
			row.Name = "Blocks"
		default:
			row.Name = collection
		}
		p.Records = append(p.Records, row)
	}
	return p
}

// renderMessage shows a simple page for errors a person can act on, such as
// an expired sign-in request.
func (s *Server) renderMessage(e echo.Context, status int, title, message string) error {
	if status == 0 {
		status = http.StatusOK
	}
	return e.Render(status, "message.html", map[string]any{
		"Title":    title,
		"Message":  message,
		"Hostname": s.config.Hostname,
	})
}
