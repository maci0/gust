package linker

import (
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gust/internal/cppcompile"
)

// Only accept options whose argument boundaries we know. In particular an
// unrecognized option may consume the added flag, read stdin or select an ABI.
var simpleOption = regexp.MustCompile(`^-(O([0-3sgz]|fast)?|g([0-3]|gdb[0-3]?|dwarf-[2-5])?|std=.+|[DUIlL].+|W(no-)?[a-zA-Z0-9_-]+|f(PIC|pic|PIE|pie|no-pie|no-PIE|no-omit-frame-pointer|function-sections|data-sections|visibility=[a-z]+|[a-z]+-prefix-map=.+)|pthread|shared|pie|no-pie|rdynamic|s|pipe|w|pedantic|ansi)$`)

var sharedName = regexp.MustCompile(`\.so(\.[0-9]+)*$`)

func eligible(args []string) string {
	args, err := cppcompile.Expand(".", args)
	if err != nil {
		return "unsupported response file"
	}
	input := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-o", "-I", "-L", "-l", "-D", "-U", "-isystem":
			i++
			if i >= len(args) || args[i] == "" || strings.HasPrefix(args[i], "-") {
				return "ambiguous option value"
			}
		case "-c", "-E", "-S", "-M", "-MM", "-fsyntax-only":
			return "compile only"
		default:
			switch {
			case strings.HasPrefix(arg, "-Wl,"):
				if !linkOptions(arg[4:]) {
					return "unsupported linker options"
				}
			case strings.HasPrefix(arg, "-fuse-ld"), strings.HasPrefix(arg, "--ld-path"), strings.HasPrefix(arg, "-B"):
				return "explicit linker selection"
			case simpleOption.MatchString(arg):
			case strings.HasPrefix(arg, "-"), strings.HasPrefix(arg, "@"):
				return "unsupported driver options"
			default:
				if !linkInput(arg) {
					return "unsupported link input"
				}
				input = true
			}
		}
	}
	if !input {
		return "no link inputs"
	}
	return ""
}

func linkOptions(value string) bool {
	words := strings.Split(value, ",")
	for i := 0; i < len(words); i++ {
		word := words[i]
		key, v, joined := strings.Cut(word, "=")
		switch key {
		case "-rpath", "--rpath", "-rpath-link", "-soname", "--soname", "--version-script", "-z":
			if !joined {
				i++
				if i == len(words) {
					return false
				}
				v = words[i]
			}
			if v == "" || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "@") {
				return false
			}
		case "-v", "--as-needed", "--no-as-needed", "--whole-archive", "--no-whole-archive",
			"--start-group", "--end-group", "--gc-sections", "--no-undefined", "--build-id",
			"--enable-new-dtags", "--disable-new-dtags", "--export-dynamic", "--hash-style", "-Bsymbolic":
		default:
			return false
		}
	}
	return true
}

// Wild 0.11 weakens a strong undefined reference to a weak DSO definition.
// Check input positions only. A -soname or -o lib.so creates a DSO.
func wildRisk(args []string) string {
	expanded, err := cppcompile.Expand(".", args)
	if err != nil {
		return "unsupported response file"
	}
	objects := make(map[string]bool)
	for i := 0; i < len(expanded); i++ {
		arg := expanded[i]
		if arg == "-o" {
			i++
		} else if strings.HasPrefix(arg, "-l") || (!strings.HasPrefix(arg, "-") && sharedName.MatchString(arg)) || strings.Contains(arg, ",-l") {
			return "Wild cannot preserve external library bindings"
		} else if strings.HasSuffix(arg, ".o") && !strings.HasPrefix(arg, "-") {
			key := filepath.Clean(arg)
			if objects[key] {
				return "Wild merges repeated object paths"
			}
			objects[key] = true
		}
	}
	return ""
}

func gcSections(args []string) bool {
	expanded, _ := cppcompile.Expand(".", args)
	for _, arg := range expanded {
		if strings.Contains(arg, "--gc-sections") {
			return true
		}
	}
	return false
}

func linkInput(path string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	switch filepath.Ext(path) {
	case ".c", ".C", ".cpp", ".cxx", ".cc", ".c++":
		return true
	case ".o", ".a":
	default:
		if !sharedName.MatchString(path) {
			return false
		}
	}
	// GNU ld accepts a text linker script as an object or shared library.
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	// Read only e_ident, e_type and e_machine. A large C++ graph may name
	// thousands of objects with thousands of sections each.
	var header [20]byte
	_, err = f.ReadAt(header[:], 0)
	if filepath.Ext(path) == ".a" {
		return string(header[:8]) == "!<arch>\n"
	}
	want := elf.ET_REL
	if sharedName.MatchString(path) {
		want = elf.ET_DYN
	}
	return err == nil && string(header[:4]) == elf.ELFMAG &&
		header[elf.EI_CLASS] == byte(elf.ELFCLASS64) && header[elf.EI_DATA] == byte(elf.ELFDATA2LSB) &&
		elf.Type(binary.LittleEndian.Uint16(header[16:18])) == want &&
		elf.Machine(binary.LittleEndian.Uint16(header[18:20])) == host
}
