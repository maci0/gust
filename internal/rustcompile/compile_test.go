package rustcompile

import (
	"os/exec"
	"testing"
)

func TestIllegalInstruction(t *testing.T) {
	for _, test := range []struct {
		name, command, stderr string
		link, want            bool
	}{
		{name: "compiler signal", command: `ulimit -c 0; kill -ILL $$`, want: true},
		{name: "bubblewrap status", command: `exit 132`, want: true},
		{name: "linker signal", command: `exit 1`, link: true, want: true,
			stderr: `{"level":"error","message":"linking with \"cc\" failed: exit status: 1","children":[{"message":"collect2: fatal error: ld terminated with signal 4 [Illegal instruction]"}]}`},
		{name: "ordinary compiler error", command: `exit 1`, link: true,
			stderr: `{"level":"error","message":"SIGNAL 4 is not a valid value"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := exec.Command("sh", "-c", test.command).Run()
			if err == nil || illegalInstruction(err, test.stderr, test.link) != test.want {
				t.Fatalf("unexpected classification of %v, %s", err, test.stderr)
			}
		})
	}
}
