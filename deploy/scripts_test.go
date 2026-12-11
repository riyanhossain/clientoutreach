package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stubDocker logs every call to $STUB_LOG and answers the few the scripts
// read. STUB_NO_COMPOSE makes `docker compose version` fail; outreach's
// setup-link prints a setup link, the sign-in address with STUB_OWNER, and
// fails with STUB_DOWN, as when the stack is not running.
const stubDocker = `#!/bin/sh
echo "$*" >>"$STUB_LOG"
case "$*" in
"compose version") [ -z "$STUB_NO_COMPOSE" ] ;;
"compose ps --quiet outreach") echo outreach-id ;;
"inspect --format"*) echo healthy ;;
"compose exec -T outreach outreach setup-link")
	[ -z "$STUB_DOWN" ] || exit 1
	if [ -n "$STUB_OWNER" ]; then
		echo "An owner account exists. Sign in at http://127.0.0.1:7878."
	else
		echo "http://127.0.0.1:7878/setup?code=stub-setup-code"
	fi
	;;
esac
`

// script is one run of a script copied into a temp checkout, with stub
// commands first on its PATH.
type script struct {
	t     *testing.T
	repo  string // the temp checkout
	path  string // the script inside it
	stubs string
	log   string
	env   []string
}

// newScript copies the repository file rel into a temp checkout at the same
// relative path and puts stubs for docker and uname ahead of the system's
// tools. Without docker, PATH holds the stubs only, so a docker the machine
// has cannot be found.
func newScript(t *testing.T, rel, uname string, docker bool) *script {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", rel))
	if err != nil {
		t.Fatal(err)
	}
	s := &script{t: t, repo: t.TempDir(), stubs: t.TempDir()}
	s.path = filepath.Join(s.repo, rel)
	s.log = filepath.Join(s.stubs, "calls.log")
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		t.Fatal(err)
	}
	s.write(s.path, string(body))
	s.write(filepath.Join(s.stubs, "uname"), "#!/bin/sh\necho "+uname+"\n")
	path := s.stubs
	if docker {
		s.write(filepath.Join(s.stubs, "docker"), stubDocker)
		path += ":/usr/bin:/bin"
	}
	s.env = []string{"PATH=" + path, "STUB_LOG=" + s.log, "HOME=" + t.TempDir()}
	return s
}

func (s *script) write(path, body string) {
	s.t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// run runs the script under sh from the checkout's root and returns its
// output and whether it succeeded.
func (s *script) run(args ...string) (string, bool) {
	s.t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command(sh, append([]string{s.path}, args...)...)
	cmd.Dir = s.repo
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// calls lists the docker commands the stub received.
func (s *script) calls() []string {
	s.t.Helper()
	b, err := os.ReadFile(s.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (s *script) read(rel string) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.repo, rel))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(b)
}

func (s *script) mode(rel string) os.FileMode {
	s.t.Helper()
	info, err := os.Stat(filepath.Join(s.repo, rel))
	if err != nil {
		s.t.Fatal(err)
	}
	return info.Mode().Perm()
}
