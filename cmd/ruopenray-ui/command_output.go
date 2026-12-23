package main

import (
	"errors"
	"os/exec"
)

// Drain both pipes even after the cap. A partial response must not be used as configuration.
type commandOutput struct {
	data     []byte
	overflow bool
}

const commandOutputLimit = 2 << 20

func (b *commandOutput) Write(p []byte) (int, error) {
	n := len(p)
	if left := commandOutputLimit - len(b.data); n > left {
		b.overflow = true
		p = p[:left]
	}
	b.data = append(b.data, p...)
	return n, nil
}

func boundedOutput(cmd *exec.Cmd) ([]byte, error) {
	var buf commandOutput
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if buf.overflow {
		return nil, errors.New("вывод команды превысил 2 МиБ")
	}
	return buf.data, err
}
