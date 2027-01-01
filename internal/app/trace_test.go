package app

import "testing"

func TestGraphName(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"build-exe", "-rpath", "lib", "--name", "two words", "--listen=-"}, "two words"},
		{nil, ""},
		{[]string{"build-lib", "--name"}, ""},
		{[]string{"build-lib", "--name", "/private/lib"}, ""},
		{[]string{"build-lib", "--name", "--listen=-"}, ""},
		{[]string{"build-lib", "--name", "one", "--name", "two"}, ""},
	} {
		if got := graphName(tc.args); got != tc.want {
			t.Fatalf("%q: got %q, want %q", tc.args, got, tc.want)
		}
	}
}
