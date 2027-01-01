package main

import (
	_ "embed"
	"example.org/check/word"
)

//go:embed greeting.txt
var greeting string

func main() { println(greeting, word.Number()) }
