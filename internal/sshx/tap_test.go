package sshx

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestTapWaitForMarker(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 64)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go func() {
		writer.Write([]byte("hello "))
		time.Sleep(10 * time.Millisecond)
		writer.Write([]byte("world"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, lost, end, err := tap.WaitFor(ctx, 0, "world")
	if err != nil {
		t.Fatal(err)
	}
	if lost {
		t.Fatal("data was lost")
	}
	if got := string(data); got != "hello world" {
		t.Fatalf("data = %q", got)
	}
	if end != int64(len("hello world")) {
		t.Fatalf("end = %d", end)
	}
}

func TestTapWaitsAfterFrom(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 64)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go func() {
		writer.Write([]byte("old word"))
		writer.Write([]byte(" new word"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// Wait until the first part is read, then look only past it.
	for tap.Position() < int64(len("old word")) {
		time.Sleep(time.Millisecond)
	}
	data, _, _, err := tap.WaitFor(ctx, int64(len("old word")), "word")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != " new word" {
		t.Fatalf("data = %q", got)
	}
}

func TestTapWaitsForSequenceTail(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 64)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go func() {
		writer.Write([]byte("marker="))
		time.Sleep(10 * time.Millisecond)
		writer.Write([]byte("0\x07rest"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, _, _, err := tap.WaitForSequence(ctx, 0, "marker=", "\x07")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "marker=0\x07" {
		t.Fatalf("data = %q", got)
	}
}

func TestTapReportsLostBytes(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 8)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go writer.Write([]byte("0123456789MARK"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, lost, _, err := tap.WaitFor(ctx, 0, "MARK")
	if err != nil {
		t.Fatal(err)
	}
	if !lost {
		t.Fatal("lost = false")
	}
	if got := string(data); got != "6789MARK" {
		t.Fatalf("data = %q", got)
	}
}

func TestTapEndOfInput(t *testing.T) {
	reader, writer := net.Pipe()
	tap := NewTap(reader, 64)
	go io.Copy(io.Discard, tap)
	writer.Write([]byte("partial"))
	writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, _, _, err := tap.WaitFor(ctx, 0, "never")
	if err != io.EOF {
		t.Fatalf("err = %v", err)
	}
	if got := string(data); got != "partial" {
		t.Fatalf("data = %q", got)
	}
}

func TestTapWaitForOSC(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 128)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go func() {
		writer.Write([]byte("\x1b]133;D;"))
		time.Sleep(10 * time.Millisecond)
		writer.Write([]byte("0\x07rest"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, _, _, err := tap.WaitForOSC(ctx, 0, "\x1b]133;D")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "\x1b]133;D;0\x07" {
		t.Fatalf("data = %q", got)
	}
}

func TestTapWakesEveryWaiter(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 128)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go writer.Write([]byte("one two"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() {
		_, _, _, err := tap.WaitFor(ctx, 0, "one")
		first <- err
	}()
	go func() {
		_, _, _, err := tap.WaitFor(ctx, 0, "two")
		second <- err
	}()
	for i, ch := range []chan error{first, second} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("waiter %d: %v", i, err)
			}
		case <-ctx.Done():
			t.Fatalf("waiter %d did not wake", i)
		}
	}
}

func TestTapWaitForData(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 128)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	release := make(chan struct{})
	go func() {
		writer.Write([]byte("one"))
		<-release
		writer.Write([]byte("two"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	first, _, end, err := tap.WaitForData(ctx, 0)
	if err != nil || string(first) != "one" {
		t.Fatalf("first = %q, %v", first, err)
	}
	close(release)
	second, _, _, err := tap.WaitForData(ctx, end)
	if err != nil || string(second) != "two" {
		t.Fatalf("second = %q, %v", second, err)
	}
}

func TestTapWaitFor633OSC(t *testing.T) {
	reader, writer := net.Pipe()
	defer writer.Close()
	tap := NewTap(reader, 128)
	defer tap.Close()
	go io.Copy(io.Discard, tap)
	go writer.Write([]byte("\x1b]633;D;0\x07"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, _, _, err := tap.WaitForOSC(ctx, 0, "\x1b]633;D")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "\x1b]633;D;0\x07" {
		t.Fatalf("data = %q", got)
	}
}
