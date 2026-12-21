package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// The launcher supplies a socket path inside a private directory. This
// listener is independent of HTTP so status reads cannot extend a session.
func serveControl(ln net.Listener, remaining func() int64, stop chan<- net.Conn) {
	start := time.Now()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		line, _ := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
		switch line {
		case "status\n":
			replyControl(c, start, remaining())
		case fmt.Sprintf("stop %d\n", os.Getpid()):
			select {
			case stop <- c:
				return
			default:
			}
		}
		_ = c.Close()
	}
}

func replyControl(c net.Conn, start time.Time, remaining int64) {
	_ = json.NewEncoder(c).Encode(map[string]int64{"pid": int64(os.Getpid()), "uptime_ms": time.Since(start).Milliseconds(), "retires_in_ms": remaining})
}
