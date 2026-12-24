package term

import (
	"errors"
	"io"
)

type State struct{}
type Winsize struct {
	Height uint16
	Width  uint16
	x      uint16
	y      uint16
}

func StdStreams() (io.ReadCloser, io.Writer, io.Writer) { return nil, io.Discard, io.Discard }
func GetFdInfo(any) (uintptr, bool)                    { return 0, false }
func IsTerminal(uintptr) bool                          { return false }
func GetWinsize(uintptr) (*Winsize, error)             { return &Winsize{Width: 120, Height: 32}, nil }
func SetWinsize(uintptr, *Winsize) error               { return nil }
func SetRawTerminal(uintptr) (*State, error)           { return &State{}, nil }
func SetRawTerminalOutput(uintptr) (*State, error)     { return &State{}, nil }
func RestoreTerminal(uintptr, *State) error            { return nil }
func SaveState(uintptr) (*State, error)                { return &State{}, nil }
func DisableEcho(uintptr, *State) error                { return nil }
func MakeRaw(uintptr) (*State, error)                  { return nil, errors.New("unsupported in wasm") }
