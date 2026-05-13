package parser

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/StepanK17/log-parser/internal/model"
)

const (
	dbCSVFileName = "ibdiagnet2.db_csv"
	sharpFileName = "ibdiagnet2.sharp_an_info"
)

type Parser struct{}

func New() *Parser {
	return &Parser{}
}

func (p *Parser) ParseZip(path string) (model.ParsedLog, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return model.ParsedLog{}, fmt.Errorf("open zip: %w", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	dbContent, err := readZipFile(&reader.Reader, dbCSVFileName)
	if err != nil {
		return model.ParsedLog{}, err
	}

	parsed, err := parseDBCSV(dbContent)
	if err != nil {
		return model.ParsedLog{}, err
	}

	sharpContent, err := readZipFile(&reader.Reader, sharpFileName)
	if err != nil {
		return model.ParsedLog{}, err
	}
	if err := mergeSharpInfo(&parsed, sharpContent); err != nil {
		return model.ParsedLog{}, err
	}

	if err := validate(parsed); err != nil {
		return model.ParsedLog{}, err
	}

	return parsed, nil
}

func readZipFile(reader *zip.Reader, name string) ([]byte, error) {
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if filepath.Base(file.Name) != name {
			continue
		}

		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("open %s in zip: %w", name, err)
		}
		defer func() {
			_ = rc.Close()
		}()

		content, err := io.ReadAll(rc)
		if err != nil {
			return nil, fmt.Errorf("read %s in zip: %w", name, err)
		}
		return content, nil
	}

	return nil, fmt.Errorf("%s not found in zip", name)
}

func parseDBCSV(content []byte) (model.ParsedLog, error) {
	sections, err := splitSections(string(content))
	if err != nil {
		return model.ParsedLog{}, err
	}

	required := []string{"NODES", "PORTS", "SWITCHES", "SYSTEM_GENERAL_INFORMATION"}
	for _, name := range required {
		if _, ok := sections[name]; !ok {
			return model.ParsedLog{}, fmt.Errorf("missing section %s", name)
		}
	}

	nodes, err := parseNodes(sections["NODES"])
	if err != nil {
		return model.ParsedLog{}, err
	}

	ports, err := parsePorts(sections["PORTS"])
	if err != nil {
		return model.ParsedLog{}, err
	}

	infoByGUID, err := parseSystemInfo(sections["SYSTEM_GENERAL_INFORMATION"])
	if err != nil {
		return model.ParsedLog{}, err
	}

	switches, err := parseSwitches(sections["SWITCHES"])
	if err != nil {
		return model.ParsedLog{}, err
	}
	for guid, raw := range switches {
		info := infoByGUID[guid]
		info.NodeGUID = guid
		info.SwitchRaw = raw
		infoByGUID[guid] = info
	}

	infos := make([]model.NodeInfo, 0, len(infoByGUID))
	for _, info := range infoByGUID {
		infos = append(infos, info)
	}

	return model.ParsedLog{
		Nodes:     nodes,
		Ports:     ports,
		NodesInfo: infos,
	}, nil
}

func splitSections(content string) (map[string]string, error) {
	sections := make(map[string]string)
	var current string
	var builder strings.Builder

	lines := strings.Split(content, "\n")
	for lineNumber, line := range lines {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "START_") {
			if current != "" {
				return nil, fmt.Errorf("section %s is not closed before line %d", current, lineNumber+1)
			}
			current = strings.TrimPrefix(strings.TrimSpace(line), "START_")
			if current == "" {
				return nil, fmt.Errorf("empty section name at line %d", lineNumber+1)
			}
			if _, exists := sections[current]; exists {
				return nil, fmt.Errorf("duplicate section %s", current)
			}
			builder.Reset()
			continue
		}
		if strings.HasPrefix(line, "END_") {
			endName := strings.TrimPrefix(strings.TrimSpace(line), "END_")
			if current == "" {
				return nil, fmt.Errorf("unexpected END_%s at line %d", endName, lineNumber+1)
			}
			if endName != current {
				return nil, fmt.Errorf("section %s closed by END_%s at line %d", current, endName, lineNumber+1)
			}
			sections[current] = strings.TrimSpace(builder.String())
			current = ""
			builder.Reset()
			continue
		}
		if current == "" {
			continue
		}
		builder.WriteString(line)
		builder.WriteByte('\n')
	}
	if current != "" {
		return nil, fmt.Errorf("section %s is not closed", current)
	}

	return sections, nil
}

func parseNodes(section string) ([]model.Node, error) {
	records, err := readCSVSection(section)
	if err != nil {
		return nil, fmt.Errorf("parse NODES: %w", err)
	}

	nodes := make([]model.Node, 0, len(records))
	for i, record := range records {
		numPorts, err := atoiField(record, "NumPorts")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		nodeType, err := atoiField(record, "NodeType")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		classVersion, err := atoiField(record, "ClassVersion")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		baseVersion, err := atoiField(record, "BaseVersion")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}

		nodeGUID, err := requiredField(record, "NodeGUID")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		nodeDesc, err := requiredField(record, "NodeDesc")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		systemImageGUID, err := requiredField(record, "SystemImageGUID")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}
		portGUID, err := requiredField(record, "PortGUID")
		if err != nil {
			return nil, fmt.Errorf("parse NODES row %d: %w", i+1, err)
		}

		nodes = append(nodes, model.Node{
			NodeGUID:        nodeGUID,
			NodeDesc:        nodeDesc,
			NodeType:        nodeType,
			NumPorts:        numPorts,
			ClassVersion:    classVersion,
			BaseVersion:     baseVersion,
			SystemImageGUID: systemImageGUID,
			PortGUID:        portGUID,
		})
	}

	return nodes, nil
}

func parsePorts(section string) ([]model.Port, error) {
	records, err := readCSVSection(section)
	if err != nil {
		return nil, fmt.Errorf("parse PORTS: %w", err)
	}

	ports := make([]model.Port, 0, len(records))
	for i, record := range records {
		portNum, err := atoiField(record, "PortNum")
		if err != nil {
			return nil, fmt.Errorf("parse PORTS row %d: %w", i+1, err)
		}
		nodeGUID, err := requiredField(record, "NodeGuid")
		if err != nil {
			return nil, fmt.Errorf("parse PORTS row %d: %w", i+1, err)
		}
		portGUID, err := requiredField(record, "PortGuid")
		if err != nil {
			return nil, fmt.Errorf("parse PORTS row %d: %w", i+1, err)
		}
		ports = append(ports, model.Port{
			NodeGUID: nodeGUID,
			PortGUID: portGUID,
			PortNum:  portNum,
			Raw:      record,
		})
	}

	return ports, nil
}

func parseSystemInfo(section string) (map[string]model.NodeInfo, error) {
	records, err := readCSVSection(section)
	if err != nil {
		return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION: %w", err)
	}

	infos := make(map[string]model.NodeInfo, len(records))
	for i, record := range records {
		guid, err := requiredField(record, "NodeGuid")
		if err != nil {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: %w", i+1, err)
		}
		if _, exists := infos[guid]; exists {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: duplicate node info %s", i+1, guid)
		}
		serialNumber, err := requiredField(record, "SerialNumber")
		if err != nil {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: %w", i+1, err)
		}
		partNumber, err := requiredField(record, "PartNumber")
		if err != nil {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: %w", i+1, err)
		}
		revision, err := requiredField(record, "Revision")
		if err != nil {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: %w", i+1, err)
		}
		productName, err := requiredField(record, "ProductName")
		if err != nil {
			return nil, fmt.Errorf("parse SYSTEM_GENERAL_INFORMATION row %d: %w", i+1, err)
		}
		infos[guid] = model.NodeInfo{
			NodeGUID:     guid,
			SerialNumber: serialNumber,
			PartNumber:   partNumber,
			Revision:     revision,
			ProductName:  productName,
		}
	}

	return infos, nil
}

func parseSwitches(section string) (map[string]map[string]string, error) {
	records, err := readCSVSection(section)
	if err != nil {
		return nil, fmt.Errorf("parse SWITCHES: %w", err)
	}

	switches := make(map[string]map[string]string, len(records))
	for i, record := range records {
		guid, err := requiredField(record, "NodeGUID")
		if err != nil {
			return nil, fmt.Errorf("parse SWITCHES row %d: %w", i+1, err)
		}
		if _, exists := switches[guid]; exists {
			return nil, fmt.Errorf("parse SWITCHES row %d: duplicate switch %s", i+1, guid)
		}
		switches[guid] = record
	}

	return switches, nil
}

func readCSVSection(section string) ([]map[string]string, error) {
	reader := csv.NewReader(bytes.NewBufferString(section))
	reader.FieldsPerRecord = -1

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("section must contain header and at least one row")
	}

	header := rows[0]
	seenHeaders := make(map[string]struct{}, len(header))
	for i, name := range header {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("header column %d is empty", i+1)
		}
		if _, exists := seenHeaders[name]; exists {
			return nil, fmt.Errorf("duplicate header column %q", name)
		}
		seenHeaders[name] = struct{}{}
		header[i] = name
	}

	records := make([]map[string]string, 0, len(rows)-1)
	for rowIndex, row := range rows[1:] {
		if len(row) != len(header) {
			return nil, fmt.Errorf("row %d has %d fields, want %d", rowIndex+1, len(row), len(header))
		}

		record := make(map[string]string, len(header))
		for i, name := range header {
			record[name] = row[i]
		}
		records = append(records, record)
	}

	return records, nil
}

func mergeSharpInfo(parsed *model.ParsedLog, content []byte) error {
	sharpByGUID, err := parseSharpInfo(string(content))
	if err != nil {
		return err
	}
	for guid, raw := range sharpByGUID {
		index := -1
		for i := range parsed.NodesInfo {
			if parsed.NodesInfo[i].NodeGUID == guid {
				index = i
				break
			}
		}
		if index == -1 {
			parsed.NodesInfo = append(parsed.NodesInfo, model.NodeInfo{
				NodeGUID: guid,
				SharpRaw: raw,
			})
			continue
		}
		parsed.NodesInfo[index].SharpRaw = raw
	}
	return nil
}

func parseSharpInfo(content string) (map[string]map[string]string, error) {
	result := make(map[string]map[string]string)
	var currentGUID string

	for lineNumber, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "---") {
			continue
		}
		if strings.HasPrefix(line, "SW_GUID=") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "SW_GUID="))
			if value == "" {
				return nil, fmt.Errorf("parse %s line %d: empty SW_GUID", sharpFileName, lineNumber+1)
			}
			currentGUID = normalizeSharpGUID(value)
			if _, exists := result[currentGUID]; exists {
				return nil, fmt.Errorf("parse %s line %d: duplicate SW_GUID %s", sharpFileName, lineNumber+1, currentGUID)
			}
			result[currentGUID] = make(map[string]string)
			continue
		}
		if currentGUID == "" {
			return nil, fmt.Errorf("parse %s line %d: key-value before SW_GUID", sharpFileName, lineNumber+1)
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("parse %s line %d: malformed key-value", sharpFileName, lineNumber+1)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("parse %s line %d: empty key", sharpFileName, lineNumber+1)
		}
		result[currentGUID][key] = strings.TrimSpace(value)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("parse %s: no switch info found", sharpFileName)
	}

	return result, nil
}

func normalizeSharpGUID(value string) string {
	if strings.HasPrefix(value, "0x") {
		return value
	}
	return "0x" + value
}

func validate(parsed model.ParsedLog) error {
	nodes := make(map[string]model.Node, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		if node.NodeGUID == "" {
			return fmt.Errorf("node has empty NodeGUID")
		}
		if _, exists := nodes[node.NodeGUID]; exists {
			return fmt.Errorf("duplicate node %s", node.NodeGUID)
		}
		nodes[node.NodeGUID] = node
	}

	ports := make(map[string]struct{}, len(parsed.Ports))
	for _, port := range parsed.Ports {
		if _, exists := nodes[port.NodeGUID]; !exists {
			return fmt.Errorf("port %s references unknown node %s", port.PortGUID, port.NodeGUID)
		}
		key := fmt.Sprintf("%s/%d", port.NodeGUID, port.PortNum)
		if _, exists := ports[key]; exists {
			return fmt.Errorf("duplicate port %s", key)
		}
		ports[key] = struct{}{}
	}

	infos := make(map[string]model.NodeInfo, len(parsed.NodesInfo))
	for _, info := range parsed.NodesInfo {
		if _, exists := nodes[info.NodeGUID]; !exists {
			return fmt.Errorf("node info references unknown node %s", info.NodeGUID)
		}
		if _, exists := infos[info.NodeGUID]; exists {
			return fmt.Errorf("duplicate node info %s", info.NodeGUID)
		}
		if info.SerialNumber == "" {
			return fmt.Errorf("node info %s has empty SerialNumber", info.NodeGUID)
		}
		if info.PartNumber == "" {
			return fmt.Errorf("node info %s has empty PartNumber", info.NodeGUID)
		}
		if info.Revision == "" {
			return fmt.Errorf("node info %s has empty Revision", info.NodeGUID)
		}
		if info.ProductName == "" {
			return fmt.Errorf("node info %s has empty ProductName", info.NodeGUID)
		}
		infos[info.NodeGUID] = info
	}
	return nil
}

func atoiField(record map[string]string, name string) (int, error) {
	value, err := requiredField(record, name)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not integer", name, value)
	}
	return parsed, nil
}

func requiredField(record map[string]string, name string) (string, error) {
	value, exists := record[name]
	if !exists {
		return "", fmt.Errorf("missing field %s", name)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("empty field %s", name)
	}
	return value, nil
}
