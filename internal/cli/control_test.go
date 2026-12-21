package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestControlIdle(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "forma-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			path := filepath.Join(dir, "ctl")
			t.Setenv("CTRN_CONTROL", path)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan int, 1)
			go func() { done <- serveOn(ctx, ln, http.NotFoundHandler(), io.Discard, io.Discard, 600*time.Millisecond) }()
			deadline := time.Now().Add(2 * time.Second)
			for {
				if _, err := os.Stat(path); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("missing control socket")
				}
				time.Sleep(time.Millisecond)
			}
			request := func(command string) int64 {
				c, err := net.Dial("unix", path)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(time.Second))
				_, _ = fmt.Fprintln(c, command)
				var reply map[string]int64
				if err = json.NewDecoder(c).Decode(&reply); err != nil || reply["pid"] != int64(os.Getpid()) {
					t.Fatalf("%v %v", reply, err)
				}
				return reply["retires_in_ms"]
			}
			before := request("status")
			time.Sleep(100 * time.Millisecond)
			if request("status") >= before-50 {
				t.Fatal("status extended idle time")
			}
			if stop {
				request(fmt.Sprintf("stop %d", os.Getpid()))
			}
			select {
			case code := <-done:
				if code != ExitOK {
					t.Fatal(code)
				}
			case <-time.After(time.Second):
				t.Fatal("still running")
			}
		})
	}
}
