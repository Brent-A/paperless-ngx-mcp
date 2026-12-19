package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxAgentUploadBytes = 32 * 1024 * 1024

func openAgentUpload(path string) (*os.File, error) {
	rootPath := os.Getenv("PAPERLESS_MCP_UPLOAD_ROOT")
	if rootPath == "" || !filepath.IsAbs(rootPath) {
		return nil, fmt.Errorf("PAPERLESS_MCP_UPLOAD_ROOT must be an explicit absolute directory")
	}
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return nil, fmt.Errorf("only PDF uploads are permitted")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("invalid upload path")
	}
	relative, err := filepath.Rel(rootPath, absolute)
	if err != nil {
		return nil, fmt.Errorf("upload is outside the configured root")
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("configured upload root is inaccessible")
	}
	defer root.Close()
	file, err := root.Open(relative)
	if err != nil {
		return nil, fmt.Errorf("upload is outside the root or inaccessible")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxAgentUploadBytes {
		file.Close()
		return nil, fmt.Errorf("upload must be a regular PDF of at most 32 MiB")
	}
	return file, nil
}
