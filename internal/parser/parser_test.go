package parser

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseZip(t *testing.T) {
	parsed, err := New().ParseZip(filepath.Join("..", "..", "data", "log.zip"))
	if err != nil {
		t.Fatalf("ParseZip() error = %v", err)
	}

	if got, want := len(parsed.Nodes), 5; got != want {
		t.Fatalf("nodes count = %d, want %d", got, want)
	}
	if got, want := len(parsed.Ports), 151; got != want {
		t.Fatalf("ports count = %d, want %d", got, want)
	}

	nodes := make(map[string]bool, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		nodes[node.NodeGUID] = true
	}
	for _, guid := range []string{"0xhost1", "0xswitch1", "0xswitch2", "0xswitch3", "0xswitch4"} {
		if !nodes[guid] {
			t.Fatalf("node %s not found", guid)
		}
	}

	infoByGUID := make(map[string]map[string]string, len(parsed.NodesInfo))
	for _, info := range parsed.NodesInfo {
		infoByGUID[info.NodeGUID] = info.SharpRaw
	}

	switch1 := infoByGUID["0xswitch1"]
	if switch1 == nil {
		t.Fatal("sharp info for 0xswitch1 not found")
	}
	if got, want := switch1["endianness"], "10"; got != want {
		t.Fatalf("0xswitch1 endianness = %q, want %q", got, want)
	}
}

func TestParseZipMissingFile(t *testing.T) {
	_, err := New().ParseZip(filepath.Join("..", "..", "data", "missing.zip"))
	if err == nil {
		t.Fatal("ParseZip() error is nil, want error")
	}
}

func TestParseZipRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{
			name: "missing sharp file",
			files: map[string]string{
				dbCSVFileName: validDBCSV,
			},
			wantErr: sharpFileName + " not found",
		},
		{
			name: "empty required node field",
			files: map[string]string{
				dbCSVFileName: strings.Replace(validDBCSV, "\"NODE_1\"", "\"\"", 1),
				sharpFileName: validSharpInfo,
			},
			wantErr: "empty field NodeDesc",
		},
		{
			name: "unclosed section",
			files: map[string]string{
				dbCSVFileName: strings.Replace(validDBCSV, "END_NODES\n\n", "", 1),
				sharpFileName: validSharpInfo,
			},
			wantErr: "section NODES is not closed",
		},
		{
			name: "duplicate port",
			files: map[string]string{
				dbCSVFileName: strings.Replace(validDBCSV, "0xnode1,0xport1,1\nEND_PORTS", "0xnode1,0xport1,1\n0xnode1,0xport2,1\nEND_PORTS", 1),
				sharpFileName: validSharpInfo,
			},
			wantErr: "duplicate port 0xnode1/1",
		},
		{
			name: "malformed sharp line",
			files: map[string]string{
				dbCSVFileName: validDBCSV,
				sharpFileName: "SW_GUID=node1\nmalformed\n",
			},
			wantErr: "malformed key-value",
		},
		{
			name: "sharp references unknown node",
			files: map[string]string{
				dbCSVFileName: validDBCSV,
				sharpFileName: "SW_GUID=unknown\nendianness = 10\n",
			},
			wantErr: "node info references unknown node 0xunknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zipPath := writeTestZip(t, tt.files)
			_, err := New().ParseZip(zipPath)
			if err == nil {
				t.Fatal("ParseZip() error is nil, want error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ParseZip() error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func writeTestZip(t *testing.T, files map[string]string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "log.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Fatalf("close zip: %v", err)
		}
	}()

	writer := zip.NewWriter(file)
	for name, content := range files {
		entry, err := writer.Create(filepath.Join("log", name))
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}

	return path
}

const validDBCSV = `START_NODES
NodeDesc,NumPorts,NodeType,ClassVersion,BaseVersion,SystemImageGUID,NodeGUID,PortGUID
"NODE_1",1,2,1,1,0xnode1,0xnode1,0xport0
END_NODES

START_PORTS
NodeGuid,PortGuid,PortNum
0xnode1,0xport1,1
END_PORTS

START_SWITCHES
NodeGUID
0xnode1
END_SWITCHES

START_SYSTEM_GENERAL_INFORMATION
NodeGuid,SerialNumber,PartNumber,Revision,ProductName
0xnode1,SN1,PN1,REV1,PRODUCT1
END_SYSTEM_GENERAL_INFORMATION
`

const validSharpInfo = `-------------------------------------------------------------------------------------------
SW_GUID=node1
-------------------------------------------------------------------------------------------
endianness = 10
`
