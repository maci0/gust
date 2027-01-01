package main

import (
	_ "embed"
	"gust/examples/go/word"
)

//go:embed greeting.txt
var greeting string

func main() { println(greeting, word.Number()) }
