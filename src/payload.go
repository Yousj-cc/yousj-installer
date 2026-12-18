package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Yousj Installer is fully self-written. One binary, three roles:
//   - pack tool   (no payload appended): GUI + `pack` CLI to build installers
//   - installer   (payload appended):    welcome -> path -> options -> progress -> done
//   - uninstaller (config-only payload): removes installed files, keeps data by default
//
// Payload layout appended after the base EXE:
//   [zip bytes][config json][footer 24B: magic "YOUSJINS" + zipLen u64 + cfgLen u64]

const payloadMagic = "YOUSJINS"
const installerVersion = "1.0.1"

type AppConfig struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Exe       string   `json:"exe"` // main executable file name inside payload
	Publisher string   `json:"publisher,omitempty"`
	IconB64   string   `json:"iconB64,omitempty"` // png, shown on welcome page
	DataDirs  []string `json:"dataDirs,omitempty"` // relative dirs preserved on upgrade/uninstall-keep
}

func (c AppConfig) iconPNG() []byte {
	if c.IconB64 == "" {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(c.IconB64)
	if err != nil {
		return nil
	}
	return b
}

type payload struct {
	cfg     AppConfig
	zipData []byte
	baseLen int64
}

// readPayload extracts the appended payload from an EXE file. Returns nil
// (no error) when the file carries no payload (plain pack tool).
func readPayload(path string) (*payload, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < 24 {
		return nil, nil
	}
	footer := make([]byte, 24)
	if _, err := f.ReadAt(footer, st.Size()-24); err != nil {
		return nil, err
	}
	if string(footer[:8]) != payloadMagic {
		return nil, nil
	}
	zipLen := int64(binary.LittleEndian.Uint64(footer[8:16]))
	cfgLen := int64(binary.LittleEndian.Uint64(footer[16:24]))
	baseLen := st.Size() - 24 - zipLen - cfgLen
	if baseLen < 0 || zipLen < 0 || cfgLen <= 0 {
		return nil, fmt.Errorf("安装包数据损坏")
	}
	zipData := make([]byte, zipLen)
	if zipLen > 0 {
		if _, err := f.ReadAt(zipData, baseLen); err != nil {
			return nil, err
		}
	}
	cfgData := make([]byte, cfgLen)
	if _, err := f.ReadAt(cfgData, baseLen+zipLen); err != nil {
		return nil, err
	}
	var cfg AppConfig
	if err := json.Unmarshal(cfgData, &cfg); err != nil {
		return nil, fmt.Errorf("安装包配置损坏：%v", err)
	}
	return &payload{cfg: cfg, zipData: zipData, baseLen: baseLen}, nil
}

// baseExeBytes returns the plain pack-tool EXE bytes (payload stripped).
func baseExeBytes(path string) ([]byte, error) {
	p, err := readPayload(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return data, nil
	}
	return data[:p.baseLen], nil
}

// appendPayload builds an installer: base EXE + zip + config + footer.
func appendPayload(base, zipData []byte, cfg AppConfig) ([]byte, error) {
	cfgData, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.Write(base)
	buf.Write(zipData)
	buf.Write(cfgData)
	footer := make([]byte, 24)
	copy(footer[:8], payloadMagic)
	binary.LittleEndian.PutUint64(footer[8:16], uint64(len(zipData)))
	binary.LittleEndian.PutUint64(footer[16:24], uint64(len(cfgData)))
	buf.Write(footer)
	return buf.Bytes(), nil
}

// zipFiles packs the given files (arcName -> diskPath) into a zip in memory.
func zipFiles(files map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// deterministic order
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sortStrings(names)
	for _, arc := range names {
		data, err := os.ReadFile(files[arc])
		if err != nil {
			return nil, err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: arc, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// collectDirFiles walks a directory, returning arcName (slash path) -> diskPath.
func collectDirFiles(root string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = path
		return nil
	})
	return files, err
}

var _ = io.Copy
var _ = strings.TrimSpace
