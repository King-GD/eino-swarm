// Command skill_quality inspects a project or library skill without opening an engine.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	if err := run(args, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func run(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("skill_quality", flag.ContinueOnError)
	dir := flags.String("memory-dir", "", "project memory or shared library directory")
	indexMax := flags.Int("index-max", config.DefaultSkillsIndexMax, "live skill index limit")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *dir == "" || flags.NArg() != 1 || *indexMax < 1 {
		return errors.New("usage: skill_quality --memory-dir DIR [--index-max N] NAME")
	}
	quality, err := memory.New(*dir, config.DefaultMemoryCharLimit).AssessSkillQuality(flags.Arg(0), *indexMax)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(quality)
}
