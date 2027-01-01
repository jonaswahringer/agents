// Command gon runs a program in a Gondolin machine that gondolin.mjs holds
// open. Gondolin's own command loses the end of long output and is not safe for
// binary data, so this one talks to the holder.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gon <socket> <request>")
		os.Exit(2)
	}
	code, err := run(os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gon:", err)
		os.Exit(125)
	}
	os.Exit(code)
}

func run(socket, request string) (int, error) {
	if !json.Valid([]byte(request)) {
		return 0, fmt.Errorf("the request is not JSON")
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, request+"\n"); err != nil {
		return 0, err
	}
	go func() {
		io.Copy(conn, os.Stdin)
		conn.(*net.UnixConn).CloseWrite()
	}()
	head := make([]byte, 5)
	for {
		if _, err := io.ReadFull(conn, head); err != nil {
			return 0, fmt.Errorf("the machine is gone: %w", err)
		}
		content := io.LimitReader(conn, int64(binary.BigEndian.Uint32(head[1:])))
		switch head[0] {
		case 1:
			_, err = io.Copy(os.Stdout, content)
		case 2:
			_, err = io.Copy(os.Stderr, content)
		default:
			text, _ := io.ReadAll(content)
			return strconv.Atoi(string(text))
		}
		if err != nil {
			return 0, err
		}
	}
}
