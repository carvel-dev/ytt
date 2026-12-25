// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"os"
	"path/filepath"
)

const defaultOutputFilePerm = 0o700

type OutputFile struct {
	relativePath string
	data         []byte
	markedType   Type
	mode         os.FileMode
	hasMode      bool
}

func NewOutputFile(relativePath string, data []byte, markedType Type) OutputFile {
	return OutputFile{
		relativePath: relativePath, data: data, markedType: markedType,
	}
}

// NewOutputFileWithMode returns an output file that preserves the given
// permission bits.
func NewOutputFileWithMode(
	relativePath string, data []byte, markedType Type, mode os.FileMode,
) OutputFile {
	file := NewOutputFile(relativePath, data, markedType)
	file.mode = mode
	file.hasMode = true
	return file
}

func (f OutputFile) RelativePath() string { return f.relativePath }
func (f OutputFile) Bytes() []byte        { return f.data }

func (f OutputFile) Path(dirPath string) string {
	return filepath.Join(dirPath, f.relativePath)
}

func (f OutputFile) Type() Type {
	return f.markedType
}

func (f OutputFile) Create(dirPath string) error {
	resultPath := f.Path(dirPath)

	err := os.MkdirAll(filepath.Dir(resultPath), 0700)
	if err != nil {
		return err
	}

	perm := os.FileMode(defaultOutputFilePerm)
	if f.hasMode {
		perm = f.mode
	}

	fd, err := os.OpenFile(resultPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}

	defer fd.Close()

	_, err = fd.Write(f.data)
	if err != nil {
		return err
	}
	if f.hasMode {
		return fd.Chmod(f.mode)
	}
	return nil
}
