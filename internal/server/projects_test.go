package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"factory/internal/host"
	"factory/internal/profile"
	"factory/internal/project"
)

// projectEnv is visibilityEnv with a project store, and the people's ids.
func projectEnv(t *testing.T) (e *env, keys, runs, ids map[string]string) {
	t.Helper()
	e, keys, runs = visibilityEnv(t)
	ps, err := project.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Projects = ps
	ids = map[string]string{}
	for _, name := range []string{"Ada", "Bob", "Cy"} {
		u, _ := e.srv.Auth.Store.ByName(name)
		ids[name] = u.ID
	}
	return e, keys, runs, ids
}

func projectOf(t *testing.T, body string) ProjectView {
	t.Helper()
	var p ProjectView
	if err := json.Unmarshal([]byte(body), &p); err != nil || p.ID == "" {
		t.Fatalf("not a project: %s", body)
	}
	return p
}

func runOf(t *testing.T, body string) host.Run {
	t.Helper()
	var r host.Run
	if err := json.Unmarshal([]byte(body), &r); err != nil || r.ID == "" {
		t.Fatalf("not a run: %s", body)
	}
	return r
}

func TestAProjectStartsWithoutARepositoryAndGetsOneLater(t *testing.T) {
	e, keys, _, ids := projectEnv(t)
	code, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"  Shop "}`)
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	p := projectOf(t, body)
	if p.Name != "Shop" || p.Owner != ids["Bob"] || p.Repo != nil || p.RunVisibility != project.Private ||
		!slices.Equal(p.People, []ProjectPerson{{ID: ids["Bob"], Name: "Bob", Owner: true}}) {
		t.Fatalf("created %+v", p)
	}
	at := "/api/projects/" + p.ID
	for _, c := range []struct{ body, want string }{
		{`{"repo":"https://github.com/octo/shop","base":"main"}`, `"repo":{"name":"octo/shop","base":"main"}`},
		{`{"repo":"Octo/Shop"}`, `"repo":{"name":"Octo/Shop","base":"main"}`},
		// another repository starts from its own default branch
		{`{"repo":"octo/site"}`, `"repo":{"name":"octo/site"}`},
		{`{"base":"dev"}`, `"repo":{"name":"octo/site","base":"dev"}`},
		{`{"base":""}`, `"repo":{"name":"octo/site"}`},
		{`{"repo":""}`, `"defaults"`},
	} {
		code, body := callAs(t, e, keys["Bob"], "PATCH", at, c.body)
		if code != 200 || !strings.Contains(body, c.want) {
			t.Errorf("PATCH %s = %d %s, want %s", c.body, code, body, c.want)
		}
	}
	if _, body := callAs(t, e, keys["Bob"], "GET", at, ""); strings.Contains(body, `"repo"`) {
		t.Fatalf("the repository stayed: %s", body)
	}
	for _, c := range []struct{ body, want string }{
		{`{"name":""}`, "needs a name"},
		{`{"repo":"not a repo"}`, "repo"},
		{`{"base":"main"}`, "has none"},
		{`{"repo":"octo/shop","base":"a..b"}`, "not a branch"},
		{`{"runVisibility":"public"}`, "runVisibility"},
		{`{"members":["nobody"]}`, "nobody with the id"},
		{`{"defaults":{"host":"nowhere"}}`, "no machine"},
		{`not json`, "JSON"},
	} {
		if code, body := callAs(t, e, keys["Bob"], "PATCH", at, c.body); code != 400 || !strings.Contains(body, c.want) {
			t.Errorf("PATCH %s = %d %s, want 400 mentioning %q", c.body, code, body, c.want)
		}
	}
	if code, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"x","base":"main"}`); code != 400 {
		t.Errorf("a base without a repository: %d %s", code, body)
	}
	if got, _ := e.srv.Projects.Get(p.ID); got.Name != "Shop" || got.Repo != nil {
		t.Fatalf("a refused change was kept: %+v", got)
	}
}

func TestAProjectsDefaultsNameAWorkerProfileAndAMachine(t *testing.T) {
	e, keys, _, _ := projectEnv(t)
	profiles, err := profile.Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	worker, err := profiles.Put(profile.Profile{Name: "Builder", Role: profile.Worker, Agent: "claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	advisor, err := profiles.Put(profile.Profile{Name: "Critic", Role: profile.Advisor, Agent: "claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Profiles = profiles
	machine := e.fleet.Hosts()[0].ID
	_, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"Shop"}`)
	at := "/api/projects/" + projectOf(t, body).ID
	if code, body := callAs(t, e, keys["Bob"], "PATCH", at, `{"defaults":{"profile":"`+worker.ID+`","host":"`+machine+`"}}`); code != 200 ||
		!strings.Contains(body, `"defaults":{"profile":"`+worker.ID+`","host":"`+machine+`"}`) {
		t.Fatalf("defaults: %d %s", code, body)
	}
	for _, id := range []string{advisor.ID, "nope"} {
		if code, body := callAs(t, e, keys["Bob"], "PATCH", at, `{"defaults":{"profile":"`+id+`"}}`); code != 400 || !strings.Contains(body, "no worker profile") {
			t.Errorf("profile %s: %d %s", id, code, body)
		}
	}
}

func TestOnlyPeopleInAProjectSeeItAndOnlyItsOwnerAndAdminsChangeIt(t *testing.T) {
	e, keys, _, ids := projectEnv(t)
	_, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"Shop","members":["`+ids["Cy"]+`"]}`)
	p := projectOf(t, body)
	if len(p.People) != 2 || p.People[1] != (ProjectPerson{ID: ids["Cy"], Name: "Cy"}) {
		t.Fatalf("people %+v", p.People)
	}
	_, body = callAs(t, e, keys["Ada"], "POST", "/api/projects", `{"name":"Ada's"}`)
	adas := projectOf(t, body)
	at := "/api/projects/" + p.ID
	for _, c := range []struct {
		who, method, path, body string
		status                  int
	}{
		{"Cy", "GET", at, "", 200},
		{"Cy", "PATCH", at, `{"name":"Mine"}`, 403},
		{"Cy", "DELETE", at, "", 403},
		{"Ada", "GET", at, "", 200},
		{"Ada", "PATCH", at, `{"instructions":"Use pnpm."}`, 200},
		{"Bob", "GET", "/api/projects/" + adas.ID, "", 404},
		{"Bob", "PATCH", "/api/projects/" + adas.ID, `{"name":"x"}`, 404},
		{"Bob", "GET", "/api/projects?scope=all", "", 403},
		{"Bob", "GET", "/api/projects?scope=some", "", 400},
		{"Bob", "GET", "/api/projects/p_nothing", "", 404},
	} {
		if code, body := callAs(t, e, keys[c.who], c.method, c.path, c.body); code != c.status {
			t.Errorf("%s: %s %s = %d %s, want %d", c.who, c.method, c.path, code, body, c.status)
		}
	}
	names := func(who, query string) []string {
		t.Helper()
		_, body := callAs(t, e, keys[who], "GET", "/api/projects"+query, "")
		var list []ProjectView
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatalf("not a list: %s", body)
		}
		out := []string{}
		for _, p := range list {
			out = append(out, p.Name)
		}
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		who, query string
		want       []string
	}{
		{"Bob", "", []string{"Shop"}},
		{"Cy", "", []string{"Shop"}},
		{"Ada", "", []string{"Ada's"}},
		{"Ada", "?scope=all", []string{"Ada's", "Shop"}},
	} {
		if got := names(c.who, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s%s: %v, want %v", c.who, c.query, got, c.want)
		}
	}
	// Taken out, Cy no longer sees it.
	if code, body := callAs(t, e, keys["Bob"], "PATCH", at, `{"members":[]}`); code != 200 {
		t.Fatalf("taking Cy out: %d %s", code, body)
	}
	if code, _ := callAs(t, e, keys["Cy"], "GET", at, ""); code != 404 {
		t.Fatalf("Cy still sees it: %d", code)
	}
	if code, _ := callAs(t, e, keys["Bob"], "DELETE", at, ""); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := callAs(t, e, keys["Bob"], "GET", at, ""); code != 404 {
		t.Fatalf("deleted, still there: %d", code)
	}
}

func TestARunIsSharedWithItsProjectOnlyWhenItsOwnerSaysSo(t *testing.T) {
	e, keys, runs, ids := projectEnv(t)
	_, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"Shop","members":["`+ids["Cy"]+`"]}`)
	shop := projectOf(t, body)
	_, body = callAs(t, e, keys["Ada"], "POST", "/api/projects", `{"name":"Ada's","runVisibility":"project"}`)
	adas := projectOf(t, body)
	bobs := "/api/runs/" + runs["Bob"]
	cySees := func() bool {
		t.Helper()
		code, _ := callAs(t, e, keys["Cy"], "GET", bobs, "")
		_, list := callAs(t, e, keys["Cy"], "GET", "/api/runs", "")
		if listed := slices.Contains(runIDs(t, list), runs["Bob"]); listed != (code == 200) {
			t.Fatalf("Cy gets Bob's run %d, but it is listed: %v", code, listed)
		}
		return code == 200
	}

	code, body := callAs(t, e, keys["Bob"], "PATCH", bobs, `{"project":"`+shop.ID+`"}`)
	if r := runOf(t, body); code != 200 || r.Project != shop.ID || r.Visibility != "private" {
		t.Fatalf("into the project: %d %s", code, body)
	}
	if cySees() {
		t.Fatal("Cy sees a private run")
	}
	if code, body := callAs(t, e, keys["Bob"], "PATCH", bobs, `{"visibility":"project"}`); code != 200 || runOf(t, body).Visibility != "project" {
		t.Fatalf("sharing: %d %s", code, body)
	}
	if !cySees() {
		t.Fatal("Cy does not see a shared run")
	}
	// Seeing it is not owning it.
	for _, c := range []struct{ method, body, want string }{
		{"PATCH", `{"visibility":"private"}`, "owner and admins"},
		{"PATCH", `{"project":""}`, "owner and admins"},
		{"DELETE", "", "owner and admins"},
		{"PUT", `{"token":"ghs_x"}`, "owner and admins"},
	} {
		path := bobs
		if c.method == "PUT" {
			path += "/github-token"
		}
		if code, body := callAs(t, e, keys["Cy"], c.method, path, c.body); code != 403 || !strings.Contains(body, c.want) {
			t.Errorf("Cy: %s %s = %d %s", c.method, c.body, code, body)
		}
	}
	for _, c := range []struct{ body, want string }{
		{`{"project":"` + adas.ID + `"}`, "no project"},
		{`{"project":"p_nothing"}`, "no project"},
		{`{"visibility":"public"}`, "visibility must be"},
		{`{"project":"","visibility":"project"}`, "without a project is private"},
	} {
		if code, body := callAs(t, e, keys["Bob"], "PATCH", bobs, c.body); code != 400 || !strings.Contains(body, c.want) {
			t.Errorf("Bob: PATCH %s = %d %s", c.body, code, body)
		}
	}
	if !cySees() {
		t.Fatal("a refused move changed who sees the run")
	}
	// Moved without a visibility, a run takes its new project's default; an
	// admin may move it into any project.
	if code, body := callAs(t, e, keys["Ada"], "PATCH", bobs, `{"project":"`+adas.ID+`"}`); code != 200 || runOf(t, body).Visibility != "project" {
		t.Fatalf("Ada moves it: %d %s", code, body)
	}
	if cySees() {
		t.Fatal("Cy sees a run of a project she is not in")
	}
	if code, body := callAs(t, e, keys["Bob"], "PATCH", bobs, `{"project":""}`); code != 200 || runOf(t, body).Project != "" || runOf(t, body).Visibility != "private" {
		t.Fatalf("out of every project: %d %s", code, body)
	}
}

func TestDeletingARunOrItsProjectForgetsWhereItBelonged(t *testing.T) {
	e, keys, _, _ := projectEnv(t)
	_, body := callAs(t, e, keys["Bob"], "POST", "/api/projects", `{"name":"Shop","runVisibility":"project"}`)
	shop := projectOf(t, body)
	for _, id := range []string{"20260102-000000-dddddd", "20260102-000000-eeeeee"} {
		// volumes that do not exist: deleting the run removes nothing
		e.mirror(t, &host.Run{ID: id, Owner: "Bob", State: host.StateIdle, WorkVolume: "factory-test-" + id + "-w", HomeVolume: "factory-test-" + id + "-h"})
		if code, body := callAs(t, e, keys["Bob"], "PATCH", "/api/runs/"+id, `{"project":"`+shop.ID+`"}`); code != 200 {
			t.Fatalf("into the project: %d %s", code, body)
		}
	}
	if code, body := callAs(t, e, keys["Bob"], "DELETE", "/api/runs/20260102-000000-dddddd", ""); code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	if got := e.srv.Projects.Run("20260102-000000-dddddd"); got.Project != "" {
		t.Fatalf("a deleted run kept its project: %+v", got)
	}
	if code, _ := callAs(t, e, keys["Bob"], "DELETE", "/api/projects/"+shop.ID, ""); code != 204 {
		t.Fatalf("delete the project: %d", code)
	}
	if _, body := callAs(t, e, keys["Bob"], "GET", "/api/runs/20260102-000000-eeeeee", ""); runOf(t, body).Project != "" || runOf(t, body).Visibility != "private" {
		t.Fatalf("the run of a deleted project: %s", body)
	}
}

func TestANewRunStartsFromItsProject(t *testing.T) {
	e, keys, _, ids := projectEnv(t)
	profiles, err := profile.Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var builder, designer profile.Profile
	for _, p := range []*profile.Profile{&builder, &designer} { // the first is the default
		if *p, err = profiles.Put(profile.Profile{Name: "Worker", Role: profile.Worker, Agent: "claude-code"}); err != nil {
			t.Fatal(err)
		}
	}
	e.srv.Profiles = profiles
	_, body := callAs(t, e, keys["Bob"], "POST", "/api/projects",
		`{"name":"Shop","members":["`+ids["Cy"]+`"],"runVisibility":"project","defaults":{"profile":"`+designer.ID+`"}}`)
	shop := projectOf(t, body)
	_, body = callAs(t, e, keys["Ada"], "POST", "/api/projects", `{"name":"Ada's"}`)
	adas := projectOf(t, body)
	for _, c := range []struct{ body, want string }{
		{`{"prompt":"x","project":"` + adas.ID + `"}`, "no project"},
		{`{"prompt":"x","visibility":"project"}`, "without a project is private"},
		{`{"prompt":"x","project":"` + shop.ID + `","visibility":"public"}`, "visibility must be"},
	} {
		if code, body := callAs(t, e, keys["Bob"], "POST", "/api/runs", c.body); code != 400 || !strings.Contains(body, c.want) {
			t.Errorf("POST %s = %d %s", c.body, code, body)
		}
	}
	if code, body := callAs(t, e, keys["Bob"], "POST", "/api/runs/20260101-000000-bbbbbb/turns", `{"prompt":"x","project":"`+shop.ID+`"}`); code != 400 || !strings.Contains(body, "PATCH") {
		t.Errorf("a project with a message: %d %s", code, body)
	}

	code, body := callAs(t, e, keys["Bob"], "POST", "/api/runs", `{"prompt":"hello","project":"`+shop.ID+`"}`)
	if code != 202 {
		t.Fatalf("start: %d %s", code, body)
	}
	run := runOf(t, body)
	if run.Project != shop.ID || run.Visibility != "project" || run.Profile != designer.ID {
		t.Fatalf("started %+v", run)
	}
	if code, _ := callAs(t, e, keys["Cy"], "GET", "/api/runs/"+run.ID, ""); code != 200 {
		t.Fatalf("Cy does not see a run shared with her project: %d", code)
	}
	// Removed since, the project's profile gives way to the server's
	// default.
	if err := profiles.Remove(designer.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := callAs(t, e, keys["Bob"], "POST", "/api/runs", `{"prompt":"hello","project":"`+shop.ID+`"}`); code != 202 || runOf(t, body).Profile != builder.ID {
		t.Fatalf("with the project's profile removed: %d %s", code, body)
	}
	if text, failed := mcpAs(t, e, keys["Cy"], "list_projects", nil); failed || !strings.Contains(text, shop.ID) || strings.Contains(text, adas.ID) {
		t.Fatalf("list_projects = %s", text)
	}
	text, failed := mcpAs(t, e, keys["Cy"], "start_run", map[string]any{"prompt": "hello", "project": shop.ID})
	if failed {
		t.Fatalf("start_run in a project: %s", text)
	}
	id := strings.TrimSuffix(strings.Fields(strings.TrimPrefix(text, "Started run "))[0], ".")
	if got := e.srv.Projects.Run(id); got != (project.RunInfo{Project: shop.ID, Visibility: project.Shared}) {
		t.Fatalf("start_run's run: %+v", got)
	}
}

func TestARunThatDoesNotStartLeavesNoPlaceInItsProject(t *testing.T) {
	e, keys, _, _ := projectEnv(t)
	path := filepath.Join(t.TempDir(), "projects.json")
	ps, err := project.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Projects = ps
	p, err := ps.Create(project.Project{Name: "Shop", Owner: "x"})
	if err != nil {
		t.Fatal(err)
	}
	// Admins may start runs in any project; there is no such machine.
	if code, body := callAs(t, e, keys["Ada"], "POST", "/api/runs", `{"prompt":"x","host":"nowhere","project":"`+p.ID+`"}`); code < 400 || !strings.Contains(body, "nowhere") {
		t.Fatalf("start: %d %s", code, body)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Runs map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.Runs) != 0 {
		t.Fatalf("runs kept: %s", b)
	}
}

func TestANewRunWorksInItsProjectsRepository(t *testing.T) {
	e, _, _ := tokenEnv(t)
	ps, err := project.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Projects = ps
	p, err := ps.Create(project.Project{Name: "Shop", Owner: "x", Repo: &project.Repo{Name: "octo/shop"}})
	if err != nil {
		t.Fatal(err)
	}
	// The project's repository is the one a run's own token must reach.
	code, body := do(t, "POST", e.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","project":"`+p.ID+`","github":{"token":"`+otherOrgToken+`"}}`)
	if code != 400 || !strings.Contains(body, "no repository octo/shop") {
		t.Errorf("a token for the project's repository: %d %s", code, body)
	}
}

func TestEveryoneMayListThePeopleToAddToAProject(t *testing.T) {
	e, keys, _, ids := projectEnv(t)
	code, body := callAs(t, e, keys["Cy"], "GET", "/api/people", "")
	var people []Person
	if err := json.Unmarshal([]byte(body), &people); code != 200 || err != nil {
		t.Fatalf("GET /api/people = %d %s", code, body)
	}
	if !slices.Contains(people, Person{ID: ids["Bob"], Name: "Bob"}) || len(people) != 3 || strings.Contains(body, "passkeys") {
		t.Fatalf("people: %s", body)
	}
	if code, _ := callAs(t, e, keys["Cy"], "GET", "/api/users", ""); code != 403 {
		t.Fatalf("a member listed the users with their passkeys: %d", code)
	}
}
