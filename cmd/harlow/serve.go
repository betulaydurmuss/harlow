package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/betulaydurmuss/harlow/internal/demo"
)

func init() {
	register(command{"demo", "write the demo recordings to a folder", demoCmd})
}

// demoFiles are the demo recordings by name.
var demoFiles = []struct {
	name  string
	write func(io.Writer) error
}{{"shop-before.har", demo.WriteBefore}, {"shop-after.har", demo.WriteAfter}}

func demoCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("demo", stderr, "")
	dir := fs.String("dir", ".", "folder to write to")
	if err := parse(fs, args, 0); err != nil {
		return err
	}
	files := map[string][]byte{"shop.budget": []byte(demo.Budget)}
	names := []string{}
	for _, d := range demoFiles {
		var buf bytes.Buffer
		if err := d.write(&buf); err != nil {
			return err
		}
		files[d.name] = buf.Bytes()
		names = append(names, d.name)
	}
	for _, name := range append(names, "shop.budget") {
		path := filepath.Join(*dir, name)
		if err := os.WriteFile(path, files[name], 0o600); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(stdout, "wrote", path); err != nil {
			return err
		}
	}
	return nil
}
