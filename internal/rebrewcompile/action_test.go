package rebrewcompile

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"
)

func exampleAction() Action {
	return Action{
		Version: Version, Profile: "msvc-6.0-sp5", Image: "sha256:" + strings.Repeat("a", 64), Runner: "wine",
		Args: []string{"/c", "one.c", "two.c"}, TimeoutMS: 1000,
		Inputs:  map[string][]byte{"one.c": []byte("int one;"), "two.c": []byte("int two;")},
		Outputs: []string{"one.obj", "two.obj"},
	}
}

func TestActionRejectsUnsafeInputs(t *testing.T) {
	if err := exampleAction().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../secret.h", "C:/secret.h", `dir\file.h`, "dir/../secret.h", "One.C", "nul.c", "ref.exe", "../.git/config", "dir/file.h "} {
		action := exampleAction()
		action.Inputs[name] = []byte("unexpected")
		if err := action.Validate(); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestActionRestrictsDeclaredProjectHeaders(t *testing.T) {
	action := exampleAction()
	action.Version = 2
	inputs := map[string][]byte{"src/project.h": []byte("#define VALUE 1")}
	action.ProjectInputs = &inputs
	if err := action.Validate(); err != nil {
		t.Fatal(err)
	}
	inputs["original/game.exe"] = []byte{0x4d, 0x5a}
	if err := action.Validate(); err == nil {
		t.Fatal("accepted a file outside the declared source and header roots")
	}
}

func TestCompilerResultPreservesPartialBatch(t *testing.T) {
	action := exampleAction()
	coff := make([]byte, 128)
	binary.LittleEndian.PutUint16(coff[0:2], 0x14c)
	binary.LittleEndian.PutUint16(coff[2:4], 1)
	copy(coff[20:], ".text")
	binary.LittleEndian.PutUint32(coff[36:40], 1)
	binary.LittleEndian.PutUint32(coff[40:44], 60)
	sum := sha256.Sum256(coff)
	out := Output{Data: coff, SHA256: hex.EncodeToString(sum[:])}
	result := Result{Decision: "compiled", Image: action.Image, ExitCode: 2, Outputs: map[string]Output{"one.obj": out}}
	if err := result.Validate(action); err != nil {
		t.Fatal(err)
	}
	result.ExitCode = 0
	if err := result.Validate(action); err == nil {
		t.Fatal("accepted missing object on successful compilation")
	}
	result.Outputs["two.obj"] = out
	if err := result.Validate(action); err != nil {
		t.Fatal(err)
	}
	coff[60] ^= 1
	if err := result.Validate(action); err == nil {
		t.Fatal("accepted corrupted object")
	}
}
