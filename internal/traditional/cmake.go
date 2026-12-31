package traditional

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const cmakeC = "CMAKE_C_COMPILER_LAUNCHER"
const cmakeCXX = "CMAKE_CXX_COMPILER_LAUNCHER"

// CMake 3.17+ reads compiler launcher defaults when configuring a project.
// Its generators store the absolute launcher alongside the real compiler.
// Leave --build alone: it must consume that existing graph, including a
// build outside Gust where the stored launcher just executes its arguments.
func configureCMake(cmd *exec.Cmd, args []string, launcher string, opts Options) {
	if opts.NoCache {
		return
	}
	// A semicolon would append another launcher argument and $< would start
	// a generator expression. Spaces in the absolute path need no escaping.
	if !filepath.IsAbs(launcher) || strings.ContainsAny(launcher, ";\r\n") || strings.Contains(launcher, "$<") {
		opts.trace("cmake", "no stable compiler launcher")
		return
	}
	if st, err := os.Stat(launcher); err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		opts.trace("cmake", "compiler launcher unavailable")
		return
	}

	env := cmd.Environ()
	var generator, source string
	skip := map[string]bool{}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		switch key {
		case cmakeC, cmakeCXX:
			skip[key] = true // Even an empty value is explicit.
		case "CMAKE_GENERATOR":
			generator = value
		}
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--build":
			opts.trace("cmake", "using the configured build tree")
			return
		case "--install", "--workflow", "--open", "--find-package", "--system-information",
			"--list-presets", "--print-config-dir", "--project-file", "-E", "-N", "-h", "-H",
			"-help", "-usage", "/?", "--version", "-version", "/V", "/version", "--":
			return
		}
		switch {
		case strings.HasPrefix(arg, "--help"), strings.HasPrefix(arg, "-P"), strings.HasPrefix(arg, "-U"):
			return
		case strings.HasPrefix(arg, "-D"), strings.HasPrefix(arg, "-G"), strings.HasPrefix(arg, "-S"):
			value := arg[2:]
			if value == "" {
				i++
				if i == len(args) {
					return
				}
				value = args[i]
			}
			switch arg[:2] {
			case "-D":
				key, _, _ := strings.Cut(value, "=")
				key, _, _ = strings.Cut(key, ":")
				skip[key] = true
			case "-G":
				generator = value
			case "-S":
				source = value
			}
		case arg == "-B" || arg == "-A" || arg == "-T" || arg == "-C" || arg == "--toolchain" ||
			arg == "--install-prefix" || arg == "--preset" || arg == "--presets-file" || arg == "-LR":
			i++ // A parameter to a configure option, never a source directory.
		case !strings.HasPrefix(arg, "-") && source == "":
			source = arg
		}
	}
	if generator != "" && !strings.Contains(generator, "Ninja") && !strings.Contains(generator, "Makefiles") {
		opts.trace("cmake", "generator without compiler launchers")
		return
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(cmd.Dir, source)
	}
	project := map[string]bool{}
	if cmakeProjectChoices(source, project) || opts.CPPLauncher == "" {
		for key := range project {
			skip[key] = true
		}
	}

	// A -D would override cache entries and presets. Environment defaults
	// let CMake itself resolve those choices and target-specific properties.
	for _, key := range []string{cmakeC, cmakeCXX} {
		if skip[key] {
			continue
		}
		env = append(env, key+"="+launcher)
		opts.trace("cmake", key+" default")
	}
	cmd.Env = env
}

var localInclude = regexp.MustCompile(`(?im)^[ \t]*include\s*\(\s*(?:"([^"\r\n]+\.cmake)"|([^\s()"]+\.cmake)(?:\s|\)))`)

// project() initializes the cache before later set(... CACHE ...) defaults.
// Follow only explicit local files, never search for modules or evaluate
// CMake expressions. Bound the scan, and leave both launchers alone on
// ambiguous declarations, unreadable local files or exceeded limits. An
// ordinary set() needs no scan because it overrides the default anyway. The
// result is false if the scan could not finish.
func cmakeProjectChoices(source string, skip map[string]bool) bool {
	root, err := os.OpenRoot(filepath.Clean(source))
	if os.IsNotExist(err) {
		return true
	}
	if err == nil {
		defer root.Close()
		if scanCMakeFiles(root, skip) {
			return true
		}
	}
	skip[cmakeC], skip[cmakeCXX] = true, true
	return false
}

var cachedLauncher = regexp.MustCompile(`(?i)\bset\s*\(\s*CMAKE_([^\s()]+)_COMPILER_LAUNCHER\s[^)]*\bCACHE\b`)

func scanCMakeFiles(root *os.Root, skip map[string]bool) bool {
	const fileLimit = 64
	remaining := int64(1 << 20)
	queue := []string{"CMakeLists.txt"}
	seen := map[string]bool{"CMakeLists.txt": true}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		st, err := root.Stat(path)
		if os.IsNotExist(err) { // Includes may be OPTIONAL.
			continue
		}
		if err != nil || !st.Mode().IsRegular() || st.Size() > remaining {
			return false
		}
		f, err := root.Open(path)
		if err != nil {
			return false
		}
		data, err := io.ReadAll(io.LimitReader(f, remaining+1))
		f.Close()
		remaining -= int64(len(data))
		if err != nil || remaining < 0 {
			return false
		}
		text := string(data)
		for _, m := range cachedLauncher.FindAllStringSubmatch(text, -1) {
			switch m[1] {
			case "C":
				skip[cmakeC] = true
			case "CXX":
				skip[cmakeCXX] = true
			default:
				if strings.Contains(m[1], "$") {
					skip[cmakeC], skip[cmakeCXX] = true, true
				}
			}
		}
		includes := localInclude.FindAllStringSubmatch(text, fileLimit+1)
		if len(includes) > fileLimit {
			return false
		}
		for _, m := range includes {
			name := m[1] + m[2]
			if rel, ok := strings.CutPrefix(name, "${CMAKE_CURRENT_LIST_DIR}/"); ok {
				name = filepath.Join(filepath.Dir(path), rel)
			}
			name = strings.TrimPrefix(name, "${CMAKE_CURRENT_SOURCE_DIR}/")
			if strings.ContainsAny(name, "$;\\") || !filepath.IsLocal(name) {
				continue
			}
			name = filepath.Clean(name)
			if !seen[name] {
				if len(seen) == fileLimit {
					return false
				}
				seen[name] = true
				queue = append(queue, name)
			}
		}
	}
	return true
}
