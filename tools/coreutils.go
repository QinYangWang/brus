package tools

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/interp"
)

const maxPortableCoreutilBytes = 32 << 20

func parseLineCountArgs(args []string) (int, []string) {
	n := 10
	var files []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			files = append(files, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-n") {
			val := strings.TrimPrefix(a, "-n")
			if val == "" && i+1 < len(args) {
				i++
				val = args[i]
			}
			if v, err := strconv.Atoi(val); err == nil && v >= 0 {
				n = min(v, 100000)
			}
			continue
		}
		if len(a) > 1 && a[0] == '-' && isDigits(a[1:]) {
			if v, err := strconv.Atoi(a[1:]); err == nil {
				n = min(v, 100000)
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		files = append(files, a)
	}
	return n, files
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func readCoreutilData(hc interp.HandlerContext, restricted bool, file string) ([]byte, error) {
	if file == "-" || file == "" {
		r := io.Reader(hc.Stdin)
		if r == nil {
			r = bytes.NewReader(nil)
		}
		return io.ReadAll(io.LimitReader(r, maxPortableCoreutilBytes))
	}
	target := resolveInterpPath(hc.Dir, file)
	if restricted {
		if err := checkInterpReadAllowed(target); err != nil {
			return nil, err
		}
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxPortableCoreutilBytes))
}

func runHeadCoreutil(hc interp.HandlerContext, restricted bool, n int, files []string) (bool, error) {
	targets := files
	if len(targets) == 0 {
		targets = []string{""}
	}
	for i, p := range targets {
		data, err := readCoreutilData(hc, restricted, p)
		if err != nil {
			fmt.Fprintln(hc.Stderr, err.Error())
			return true, interp.ExitStatus(1)
		}
		if len(files) > 1 {
			if i > 0 {
				fmt.Fprintln(hc.Stdout)
			}
			fmt.Fprintf(hc.Stdout, "==> %s <==\n", p)
		}
		pos := 0
		for c := 0; c < n && pos < len(data); c++ {
			idx := bytes.IndexByte(data[pos:], '\n')
			if idx < 0 {
				pos = len(data)
				break
			}
			pos += idx + 1
		}
		_, _ = hc.Stdout.Write(data[:pos])
	}
	return true, nil
}

func runTailCoreutil(hc interp.HandlerContext, restricted bool, n int, files []string) (bool, error) {
	targets := files
	if len(targets) == 0 {
		targets = []string{""}
	}
	for i, p := range targets {
		data, err := readCoreutilData(hc, restricted, p)
		if err != nil {
			fmt.Fprintln(hc.Stderr, err.Error())
			return true, interp.ExitStatus(1)
		}
		if len(files) > 1 {
			if i > 0 {
				fmt.Fprintln(hc.Stdout)
			}
			fmt.Fprintf(hc.Stdout, "==> %s <==\n", p)
		}
		writeTailLines(hc.Stdout, data, n)
	}
	return true, nil
}

func writeTailLines(w io.Writer, data []byte, n int) {
	if n <= 0 || len(data) == 0 {
		return
	}
	body := data
	if body[len(body)-1] == '\n' {
		body = body[:len(body)-1]
	}
	if len(body) == 0 {
		_, _ = w.Write([]byte("\n"))
		return
	}
	newlines := 0
	start := len(body)
	for start > 0 && newlines < n {
		start--
		if body[start] == '\n' {
			newlines++
			if newlines == n {
				start++
				break
			}
		}
	}
	_, _ = w.Write(body[start:])
	_, _ = w.Write([]byte("\n"))
}

func parseWCArgs(args []string) (string, []string) {
	var flags []byte
	var files []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") && a != "-" {
			for i := 1; i < len(a); i++ {
				switch a[i] {
				case 'l', 'w', 'c':
					flags = append(flags, a[i])
				}
			}
			continue
		}
		files = append(files, a)
	}
	if len(flags) == 0 {
		flags = []byte{'l', 'w', 'c'}
	}
	return string(flags), files
}

func runWCCoreutil(hc interp.HandlerContext, restricted bool, mode string, files []string) (bool, error) {
	targets := files
	if len(targets) == 0 {
		targets = []string{""}
	}
	for _, p := range targets {
		data, err := readCoreutilData(hc, restricted, p)
		if err != nil {
			fmt.Fprintln(hc.Stderr, err.Error())
			return true, interp.ExitStatus(1)
		}
		var nums []string
		for i := 0; i < len(mode); i++ {
			switch mode[i] {
			case 'l':
				nums = append(nums, strconv.Itoa(bytes.Count(data, []byte{'\n'})))
			case 'w':
				nums = append(nums, strconv.Itoa(len(bytes.Fields(data))))
			case 'c':
				nums = append(nums, strconv.Itoa(len(data)))
			}
		}
		line := strings.Join(nums, " ")
		if p != "" {
			line += " " + p
		}
		fmt.Fprintln(hc.Stdout, line)
	}
	return true, nil
}
