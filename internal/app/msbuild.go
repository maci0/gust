package app

import (
	"context"

	"gust/internal/traditional"
)

func runMSBuild(ctx context.Context, opts options, name string, args []string) int {
	client := build{opts: opts}
	// dotnet can also launch arbitrary applications and tools. Only the
	// explicit build verbs get compiler aliases.
	if name == "dotnet" && (len(args) == 0 || args[0] != "build" && args[0] != "msbuild") {
		client.report(event{Event: "local", Command: name, Reason: "outside dotnet build and dotnet msbuild"})
		return traditional.Run(ctx, name, args, traditional.Options{NoCache: true})
	}
	client.report(event{Event: "local", Command: name, Reason: "MSBuild owns managed compilers and the build graph"})
	return runCPP(ctx, opts, name, args)
}
