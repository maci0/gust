package fleet

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gust/internal/worker"
)

func TestProviderCommands(t *testing.T) {
	const script = `echo "$HOME" 'it'"'"'s'`
	for _, c := range []struct {
		config Config
		name   string
		want   []string
	}{
		{Config{}, "gust-1", []string{"sortie", "exec", "gust-1", "--", script}},
		{Config{Provider: "sortie", Sortie: "go/bin/sortie"}, "gust-1", []string{"go/bin/sortie", "exec", "gust-1", "--", script}},
		{Config{Provider: "kubectl exec -i {name} -c build -- sh -c {script}"}, "team/builder-0", []string{"kubectl", "exec", "-i", "team/builder-0", "-c", "build", "--", "sh", "-c", script}},
		{Config{Provider: "env -i HOME=/srv/{name} sh -c {script}"}, "a", []string{"env", "-i", "HOME=/srv/a", "sh", "-c", script}},
	} {
		c.config.Workers = []string{c.name}
		got, err := c.config.arguments(c.name, script)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, %v", c.config.Provider, got, err)
		}
	}
	// A script that contains a placeholder is data, not a template.
	c := Config{Provider: "run {name} {script}", Workers: []string{"a"}}
	if got, err := c.arguments("a", "echo {name} {script}"); err != nil || got[2] != "echo {name} {script}" {
		t.Errorf("%q %v", got, err)
	}
}

func TestInvalidProvidersAndNames(t *testing.T) {
	for _, provider := range []string{"docker", "run {name}", "run {script}", "{name} {script}", "-x {name} {script}"} {
		if (Config{Provider: provider}).Validate() == nil {
			t.Errorf("accepted provider %q", provider)
		}
	}
	if (Config{Provider: "ssh", Sortie: "sortie"}).Validate() == nil {
		t.Error("accepted a Sortie path for SSH")
	}
	for _, name := range []string{"-oProxyCommand=x", "", "a b", "a;b", "$(id)", "a\nb", "a'b", ","} {
		if (Config{Provider: "ssh", Workers: []string{name}}).Validate() == nil {
			t.Errorf("accepted machine %q", name)
		}
	}
	if (Config{Workers: []string{"office"}}).Validate() == nil {
		t.Error("accepted a Sortie session without the gust- prefix")
	}
	if (Config{Provider: "ssh", Workers: []string{"me@office-1", "10.0.0.7", "gust-1"}}).Validate() != nil {
		t.Error("refused ordinary SSH hosts")
	}
	c := Config{Provider: "ssh", Workers: []string{"office"}}
	if _, err := c.Exec(t.Context(), "elsewhere", "true"); err == nil {
		t.Error("reached a machine that was not enrolled")
	}
	if _, err := c.DistccHosts(); err == nil {
		t.Error("offered distcc a provider it cannot use")
	}
}

// A shell on the SSH host must receive every argument unchanged.
func TestQuotingSurvivesAShell(t *testing.T) {
	for _, text := range []string{"plain", "", "a b", `it's`, `"$HOME" \ ` + "`id`", "line\nline", "*?[x]"} {
		out, err := exec.Command("/bin/sh", "-c", "printf %s "+quote(text)).Output()
		if err != nil || string(out) != text {
			t.Errorf("%q became %q, %v", text, out, err)
		}
	}
}

func TestProviderSettings(t *testing.T) {
	isolatedConfig(t)
	if err := (Config{Workers: []string{"gust-1"}, Sortie: "go/bin/sortie"}).Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_PROVIDER", "ssh")
	t.Setenv("GUST_WORKERS", "office")
	c, err := Load("", "")
	if err != nil || c.Provider != "ssh" || c.Sortie != "" || c.Reach() != "ssh" {
		t.Fatalf("%+v %v", c, err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUST_PROVIDER", "")
	t.Setenv("GUST_WORKERS", "")
	if c, err = Load("", ""); err != nil || c.Provider != "ssh" || c.Workers[0] != "office" {
		t.Fatalf("lost the saved provider: %+v %v", c, err)
	}
}

func TestWorkersThroughOtherProviders(t *testing.T) {
	for _, provider := range []string{"ssh", "other-tool run {name} now {script}"} {
		for _, via := range []bool{false, true} {
			p := fakePool(t, "office-1", "office-2")
			p.config.Provider, p.config.Sortie = provider, ""
			home := os.Getenv("HOME")
			// Both stand-ins end in the same fake session as Sortie's.
			const tool = "#!/bin/sh\ntest \"$1 $3 $#\" = 'run now 4' || exit 90\nexec sortie exec \"$2\" -- \"$4\"\n"
			if err := os.WriteFile(filepath.Join(home, "other-tool"), []byte(tool), 0700); err != nil {
				t.Fatal(err)
			}
			const ssh = `#!/bin/sh
for last; do host=$previous; previous=$last; done
case "$host" in
office-*) exec sortie exec "$host" -- "$last" ;;
gateway) echo GUST-HAVE; exec "$FLEET_TEST_BIN" -test.run='^TestRelayPeer$' -- relay ;;
esac
exit 255
`
			if err := os.WriteFile(filepath.Join(home, "ssh"), []byte(ssh), 0700); err != nil {
				t.Fatal(err)
			}
			if via {
				p.config.Via = "gateway"
			}
			for i, err := range p.Check() {
				if err != nil {
					t.Fatalf("%s, gateway %t, machine %d: %v", provider, via, i, err)
				}
			}
			if _, name, err := p.Compile(fixturePlan()); !errors.Is(err, worker.ErrAction) || !strings.HasPrefix(name, "office-") {
				t.Fatal(name, err)
			}
		}
	}
}
