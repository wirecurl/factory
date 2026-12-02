package images

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestARepositorysImageRunsItsPinnedVersions builds a repository's image
// on a small base with mise, as the sandbox image has it, and runs it. It
// needs Docker and the network: FACTORY_DOCKER_TEST=1 turns it on.
func TestARepositorysImageRunsItsPinnedVersions(t *testing.T) {
	if os.Getenv("FACTORY_DOCKER_TEST") == "" {
		t.Skip("set FACTORY_DOCKER_TEST=1 to build images with Docker")
	}
	base := "factory-test-base"
	df := `FROM node:24-bookworm-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends curl ca-certificates >/dev/null && rm -rf /var/lib/apt/lists/* \
 && curl -fsSL -o /usr/local/bin/mise https://github.com/jdx/mise/releases/download/v2026.12.0/mise-v2026.12.0-linux-x64 && chmod 755 /usr/local/bin/mise
ENV PATH=/home/node/.local/share/mise/shims:/usr/local/share/mise/shims:/home/node/.local/bin:$PATH MISE_TRUSTED_CONFIG_PATHS=/work MISE_IDIOMATIC_VERSION_FILE_ENABLE_TOOLS=node,python MISE_YES=1
RUN mkdir -p /work && chown node:node /work
USER node
WORKDIR /work
`
	cmd := exec.Command("docker", "build", "-q", "-t", base, "-")
	cmd.Stdin = strings.NewReader(df)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("base: %v: %s", err, out)
	}
	t.Cleanup(func() { exec.Command("docker", "image", "rm", "-f", base).Run() })

	r := &Repos{Base: base}
	repo := "factory-test/shop"
	t.Cleanup(func() { exec.Command("docker", "image", "rm", "-f", RepoImage(repo)).Run() })
	s := Setup{Packages: []string{"libpq5"}, Script: "touch /etc/factory-setup-ran\n"}
	tools := map[string][]byte{"mise.toml": []byte("[tools]\nnode = \"22.12.0\"\n[hooks]\npostinstall = \"touch /tmp/hook-ran\"\n")}
	wait := func() RepoState {
		deadline := time.Now().Add(10 * time.Minute)
		for time.Now().Before(deadline) {
			if st := r.State(context.Background(), repo, s, tools); !st.Build.Running {
				return st
			}
			time.Sleep(time.Second)
		}
		t.Fatal("the build did not end")
		return RepoState{}
	}
	if err := r.Start(repo, s, tools); err != nil {
		t.Fatal(err)
	}
	st := wait()
	if st.Build.Error != "" || !st.Present || !st.Current {
		t.Fatalf("state %+v\n%s", st, strings.Join(st.Build.Log, "\n"))
	}
	first := st.Image.ID

	out, err := exec.Command("docker", "run", "--rm", RepoImage(repo), "sh", "-c",
		`printf '[tools]\nnode = "22.12.0"\n' > mise.toml; node --version; ls /etc/factory-setup-ran; ldconfig -p | grep -c libpq.so; ls /tmp/hook-ran 2>&1; echo "home installs: $(du -s /home/node/.local/share/mise 2>/dev/null | cut -f1)"`).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v: %s", err, out)
	}
	for _, want := range []string{"v22.12.0", "/etc/factory-setup-ran", "No such file"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the image lacks %q:\n%s", want, out)
		}
	}

	if h := string(out); !strings.Contains(h, "home installs: 0\n") && !strings.Contains(h, "home installs: \n") {
		t.Errorf("versions were installed into the home:\n%s", out)
	}

	// A changed setup builds again and the old image goes.
	s.Packages = nil
	if r.Current(context.Background(), repo, s, tools) {
		t.Fatal("a changed setup counts as current")
	}
	if err := r.Start(repo, s, tools); err != nil {
		t.Fatal(err)
	}
	if st := wait(); st.Build.Error != "" || st.Image.ID == first {
		t.Fatalf("rebuild %+v", st)
	}
	if err := exec.Command("docker", "image", "inspect", first).Run(); err == nil {
		t.Fatal("the old image stayed")
	}
}
