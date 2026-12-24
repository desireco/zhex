package lang

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The examples/sse pair needs two programs at once, so it is not a website
// example: run the server on a free port and point the client at it.
func TestExampleSSEServerAndClient(t *testing.T) {
	load := func(name string) (string, string) {
		path := filepath.Join("..", "..", "examples", "sse", name)
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return path, string(source)
	}
	serverPath, server := load("server.zhex")
	clientPath, client := load("client.zhex")

	read, write := io.Pipe()
	served := make(chan error, 1)
	go func() {
		err := RunWithModules(serverPath, server, strings.NewReader(""), write, nil, []string{"0"}, nil)
		write.CloseWithError(err)
		served <- err
	}()
	line, err := bufio.NewReader(read).ReadString('\n')
	if err != nil {
		t.Fatalf("server did not start: %v", err)
	}
	url := strings.TrimSpace(strings.TrimPrefix(line, "listening on "))

	var out strings.Builder
	if err := RunWithModules(clientPath, client, strings.NewReader(""), &out, nil, []string{url}, nil); err != nil {
		t.Fatal(err)
	}
	if want := "Events\narrive\none\nat\na\ntime.\nevents: 6\n"; out.String() != want {
		t.Fatalf("client output %q; want %q", out.String(), want)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
