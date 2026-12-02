package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"sort"
	"strings"
	"time"

	"factory/internal/images"
	"factory/internal/repo"
)

// A repository's setup is what its image adds to the sandbox image; only
// admins change it, under /api/images. The image is built on this server
// and goes to hosts when a run of the repository starts there.

// RepoSetup is a repository's setup and its image.
type RepoSetup struct {
	Repo  string            `json:"repo"`
	Setup images.Setup      `json:"setup"`
	State *images.RepoState `json:"state,omitempty"`
	// Tools are the version files the repository has, whose versions the
	// image installs; ToolsError says why they could not be read.
	Tools      []string `json:"tools,omitempty"`
	ToolsError string   `json:"toolsError,omitempty"`
}

// setupRepo reads the repository of a setup path, owner/name in lower case.
func setupRepo(r *http.Request) (string, error) {
	return repo.Parse(strings.ToLower(r.PathValue("owner") + "/" + r.PathValue("name")))
}

// repoTools fetches the version files of repo's default branch.
func (s *Server) repoTools(ctx context.Context, name string) (map[string][]byte, error) {
	gh, _, err := s.gh(s.Config.Get().Git.Credential)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, f := range images.ToolFiles {
		b, ok, err := gh.File(ctx, name, f)
		if err != nil {
			return nil, err
		}
		if ok {
			out[f] = b
		}
	}
	return out, nil
}

func names(files map[string][]byte) []string {
	out := make([]string, 0, len(files))
	for n := range files {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (s *Server) listSetups(w http.ResponseWriter, r *http.Request) {
	out := []RepoSetup{}
	for name, setup := range s.Config.Get().Setups {
		rs := RepoSetup{Repo: name, Setup: setup}
		if s.Repos != nil {
			st := s.Repos.State(r.Context(), name, setup, nil)
			st.Current = false // unknown without the repository's files
			rs.State = &st
		}
		out = append(out, rs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repo < out[j].Repo })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getSetup(w http.ResponseWriter, r *http.Request) {
	name, err := setupRepo(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.setupView(r.Context(), name))
}

// setupView is a repository's setup with its image, checked against the
// repository's version files as they are now.
func (s *Server) setupView(ctx context.Context, name string) RepoSetup {
	rs := RepoSetup{Repo: name, Setup: s.Config.Get().Setups[name]}
	tools, err := s.repoTools(ctx, name)
	if err != nil {
		rs.ToolsError = err.Error()
	}
	rs.Tools = names(tools)
	if s.Repos != nil {
		st := s.Repos.State(ctx, name, rs.Setup, tools)
		rs.State = &st
	}
	return rs
}

func (s *Server) putSetup(w http.ResponseWriter, r *http.Request) {
	name, err := setupRepo(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var setup images.Setup
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&setup); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	setup.Packages = strings.Fields(strings.Join(setup.Packages, " "))
	if err := setup.Validate(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	c := s.Config.Get()
	c.Setups = maps.Clone(c.Setups)
	if c.Setups == nil {
		c.Setups = map[string]images.Setup{}
	}
	c.Setups[name] = setup
	if err := s.Config.Put(c); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.buildRepo(r.Context(), name); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.setupView(r.Context(), name))
}

func (s *Server) buildSetup(w http.ResponseWriter, r *http.Request) {
	name, err := setupRepo(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := s.Config.Get().Setups[name]; !ok {
		fail(w, http.StatusNotFound, name+" has no setup")
		return
	}
	if err := s.buildRepo(r.Context(), name); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.setupView(r.Context(), name))
}

func (s *Server) deleteSetup(w http.ResponseWriter, r *http.Request) {
	name, err := setupRepo(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	c := s.Config.Get()
	if _, ok := c.Setups[name]; ok {
		c.Setups = maps.Clone(c.Setups)
		delete(c.Setups, name)
		if err := s.Config.Put(c); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if s.Repos != nil {
		if err := s.Repos.Remove(r.Context(), name); err != nil {
			fail(w, http.StatusConflict, "the setup is gone, but its image stays: "+err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// buildRepo starts a build of repo's image from its setup and the
// version files of its default branch.
func (s *Server) buildRepo(ctx context.Context, name string) error {
	if s.Repos == nil {
		return errors.New("this server builds no images")
	}
	tools, err := s.repoTools(ctx, name)
	if err != nil {
		return err
	}
	return s.Repos.Start(name, s.Config.Get().Setups[name], tools)
}

// RebuildRepos builds every repository's image again, after the sandbox
// image changed under them, one after the other.
func (s *Server) RebuildRepos() {
	for name := range s.Config.Get().Setups {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := s.buildRepo(ctx, name)
		cancel()
		if err != nil {
			log.Printf("image of %s: %v", name, err)
			continue
		}
		for s.Repos.State(context.Background(), name, images.Setup{}, nil).Build.Running {
			time.Sleep(5 * time.Second)
		}
	}
}

// repoImage is the image a new run of repo gets: its own, when it has a
// setup and the image is there; "" for the sandbox image.
func (s *Server) repoImage(ctx context.Context, name string) string {
	if s.Repos == nil || name == "" {
		return ""
	}
	name = strings.ToLower(name)
	if _, ok := s.Config.Get().Setups[name]; !ok {
		return ""
	}
	img := images.RepoImage(name)
	if _, err := images.Inspect(ctx, img); err != nil {
		return ""
	}
	return img
}
