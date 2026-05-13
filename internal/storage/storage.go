package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	_ "github.com/lib/pq"

	"github.com/StepanK17/log-parser/internal/model"
)

type Storage struct {
	db *sql.DB
}

func Open(databaseURL string) (*Storage, error) {
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	return &Storage{db: db}, nil
}

func (s *Storage) Close() error {
	return s.db.Close()
}

func (s *Storage) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Storage) Migrate(ctx context.Context) error {
	content, err := os.ReadFile("migrations/001_init.sql")
	if err != nil {
		return fmt.Errorf("read migration: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, string(content)); err != nil {
		return fmt.Errorf("apply migration: %w", err)
	}

	return nil
}

func (s *Storage) SaveParsedLog(ctx context.Context, sourcePath string, parsed model.ParsedLog) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer rollback(tx)

	logID, err := insertLog(ctx, tx, sourcePath)
	if err != nil {
		return 0, err
	}

	nodeIDs, err := insertNodes(ctx, tx, logID, parsed.Nodes)
	if err != nil {
		return 0, err
	}

	if err := insertPorts(ctx, tx, logID, nodeIDs, parsed.Ports); err != nil {
		return 0, err
	}

	if err := insertNodesInfo(ctx, tx, logID, nodeIDs, parsed.NodesInfo); err != nil {
		return 0, err
	}

	if err := updateLogSuccess(ctx, tx, logID, len(parsed.Nodes), len(parsed.Ports)); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit tx: %w", err)
	}

	return logID, nil
}

func (s *Storage) SaveFailedLog(ctx context.Context, sourcePath string, parseErr error) (int64, error) {
	var id int64
	errText := ""
	if parseErr != nil {
		errText = parseErr.Error()
	}

	err := s.db.QueryRowContext(ctx, `
		INSERT INTO logs (source_path, status, error, parsed_at)
		VALUES ($1, 'failed', $2, $3)
		RETURNING id
	`, sourcePath, errText, time.Now().UTC()).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert failed log: %w", err)
	}

	return id, nil
}

func (s *Storage) GetLog(ctx context.Context, id int64) (model.LogMeta, error) {
	var meta model.LogMeta
	var errText sql.NullString
	var parsedAt sql.NullTime
	var createdAt time.Time

	err := s.db.QueryRowContext(ctx, `
		SELECT id, source_path, status, error, nodes_count, ports_count, created_at, parsed_at
		FROM logs
		WHERE id = $1
	`, id).Scan(
		&meta.ID,
		&meta.SourcePath,
		&meta.Status,
		&errText,
		&meta.NodesCount,
		&meta.PortsCount,
		&createdAt,
		&parsedAt,
	)
	if err != nil {
		return model.LogMeta{}, fmt.Errorf("get log %d: %w", id, err)
	}

	meta.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	if errText.Valid {
		meta.Error = &errText.String
	}
	if parsedAt.Valid {
		value := parsedAt.Time.UTC().Format(time.RFC3339)
		meta.ParsedAt = &value
	}

	return meta, nil
}

func (s *Storage) GetTopology(ctx context.Context, logID int64) (model.Topology, error) {
	exists, err := s.logExists(ctx, logID)
	if err != nil {
		return model.Topology{}, err
	}
	if !exists {
		return model.Topology{}, fmt.Errorf("log %d: %w", logID, sql.ErrNoRows)
	}

	nodes, err := s.listNodesByLog(ctx, logID)
	if err != nil {
		return model.Topology{}, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, node_id, node_guid, port_guid, port_num
		FROM ports
		WHERE log_id = $1
		ORDER BY node_guid, port_num
	`, logID)
	if err != nil {
		return model.Topology{}, fmt.Errorf("list topology ports for log %d: %w", logID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	ports := make([]model.TopologyPort, 0)
	for rows.Next() {
		var port model.TopologyPort
		if err := rows.Scan(&port.ID, &port.NodeID, &port.NodeGUID, &port.PortGUID, &port.PortNum); err != nil {
			return model.Topology{}, fmt.Errorf("scan topology port: %w", err)
		}
		ports = append(ports, port)
	}
	if err := rows.Err(); err != nil {
		return model.Topology{}, fmt.Errorf("iterate topology ports: %w", err)
	}

	return model.Topology{
		LogID: logID,
		Nodes: nodes,
		Ports: ports,
		Edges: []model.TopologyEdge{},
	}, nil
}

func (s *Storage) GetNode(ctx context.Context, nodeID int64) (model.NodeDetails, error) {
	var node model.Node
	err := s.db.QueryRowContext(ctx, `
		SELECT id, log_id, node_guid, node_desc, node_type, num_ports, class_version, base_version, system_image_guid, port_guid
		FROM nodes
		WHERE id = $1
	`, nodeID).Scan(
		&node.ID,
		&node.LogID,
		&node.NodeGUID,
		&node.NodeDesc,
		&node.NodeType,
		&node.NumPorts,
		&node.ClassVersion,
		&node.BaseVersion,
		&node.SystemImageGUID,
		&node.PortGUID,
	)
	if err != nil {
		return model.NodeDetails{}, fmt.Errorf("get node %d: %w", nodeID, err)
	}

	info, err := s.getNodeInfo(ctx, nodeID)
	if err != nil {
		return model.NodeDetails{}, err
	}

	return model.NodeDetails{
		Node: node,
		Info: info,
	}, nil
}

func (s *Storage) GetPortsByNode(ctx context.Context, nodeID int64) ([]model.Port, error) {
	exists, err := s.nodeExists(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("node %d: %w", nodeID, sql.ErrNoRows)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, log_id, node_id, node_guid, port_guid, port_num, raw
		FROM ports
		WHERE node_id = $1
		ORDER BY port_num
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("list ports for node %d: %w", nodeID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	ports := make([]model.Port, 0)
	for rows.Next() {
		var port model.Port
		var raw []byte
		if err := rows.Scan(&port.ID, &port.LogID, &port.NodeID, &port.NodeGUID, &port.PortGUID, &port.PortNum, &raw); err != nil {
			return nil, fmt.Errorf("scan port: %w", err)
		}
		if err := json.Unmarshal(raw, &port.Raw); err != nil {
			return nil, fmt.Errorf("unmarshal port raw %d: %w", port.ID, err)
		}
		ports = append(ports, port)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ports: %w", err)
	}

	return ports, nil
}

func (s *Storage) logExists(ctx context.Context, logID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM logs WHERE id = $1)
	`, logID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check log %d exists: %w", logID, err)
	}
	return exists, nil
}

func (s *Storage) nodeExists(ctx context.Context, nodeID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM nodes WHERE id = $1)
	`, nodeID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check node %d exists: %w", nodeID, err)
	}
	return exists, nil
}

func (s *Storage) listNodesByLog(ctx context.Context, logID int64) ([]model.Node, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, log_id, node_guid, node_desc, node_type, num_ports, class_version, base_version, system_image_guid, port_guid
		FROM nodes
		WHERE log_id = $1
		ORDER BY node_type, node_desc
	`, logID)
	if err != nil {
		return nil, fmt.Errorf("list nodes for log %d: %w", logID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	nodes := make([]model.Node, 0)
	for rows.Next() {
		var node model.Node
		if err := rows.Scan(
			&node.ID,
			&node.LogID,
			&node.NodeGUID,
			&node.NodeDesc,
			&node.NodeType,
			&node.NumPorts,
			&node.ClassVersion,
			&node.BaseVersion,
			&node.SystemImageGUID,
			&node.PortGUID,
		); err != nil {
			return nil, fmt.Errorf("scan node: %w", err)
		}
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate nodes: %w", err)
	}

	return nodes, nil
}

func (s *Storage) getNodeInfo(ctx context.Context, nodeID int64) (*model.NodeInfo, error) {
	var info model.NodeInfo
	var serialNumber sql.NullString
	var partNumber sql.NullString
	var revision sql.NullString
	var productName sql.NullString
	var switchRaw []byte
	var sharpRaw []byte

	err := s.db.QueryRowContext(ctx, `
		SELECT id, log_id, node_id, node_guid, serial_number, part_number, revision, product_name, switch_raw, sharp_raw
		FROM nodes_info
		WHERE node_id = $1
	`, nodeID).Scan(
		&info.ID,
		&info.LogID,
		&info.NodeID,
		&info.NodeGUID,
		&serialNumber,
		&partNumber,
		&revision,
		&productName,
		&switchRaw,
		&sharpRaw,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get node info %d: %w", nodeID, err)
	}

	info.SerialNumber = nullableValue(serialNumber)
	info.PartNumber = nullableValue(partNumber)
	info.Revision = nullableValue(revision)
	info.ProductName = nullableValue(productName)
	if err := json.Unmarshal(switchRaw, &info.SwitchRaw); err != nil {
		return nil, fmt.Errorf("unmarshal switch raw for node %d: %w", nodeID, err)
	}
	if err := json.Unmarshal(sharpRaw, &info.SharpRaw); err != nil {
		return nil, fmt.Errorf("unmarshal sharp raw for node %d: %w", nodeID, err)
	}

	return &info, nil
}

func insertLog(ctx context.Context, tx *sql.Tx, sourcePath string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO logs (source_path, status)
		VALUES ($1, 'processing')
		RETURNING id
	`, sourcePath).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert log: %w", err)
	}

	return id, nil
}

func insertNodes(ctx context.Context, tx *sql.Tx, logID int64, nodes []model.Node) (map[string]int64, error) {
	nodeIDs := make(map[string]int64, len(nodes))
	for _, node := range nodes {
		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO nodes (
				log_id,
				node_guid,
				node_desc,
				node_type,
				num_ports,
				class_version,
				base_version,
				system_image_guid,
				port_guid
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id
		`,
			logID,
			node.NodeGUID,
			node.NodeDesc,
			node.NodeType,
			node.NumPorts,
			node.ClassVersion,
			node.BaseVersion,
			node.SystemImageGUID,
			node.PortGUID,
		).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("insert node %s: %w", node.NodeGUID, err)
		}
		nodeIDs[node.NodeGUID] = id
	}

	return nodeIDs, nil
}

func insertPorts(ctx context.Context, tx *sql.Tx, logID int64, nodeIDs map[string]int64, ports []model.Port) error {
	for _, port := range ports {
		nodeID, ok := nodeIDs[port.NodeGUID]
		if !ok {
			return fmt.Errorf("port %s references unknown node %s", port.PortGUID, port.NodeGUID)
		}

		raw, err := json.Marshal(port.Raw)
		if err != nil {
			return fmt.Errorf("marshal port raw %s/%d: %w", port.NodeGUID, port.PortNum, err)
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO ports (
				log_id,
				node_id,
				node_guid,
				port_guid,
				port_num,
				raw
			)
			VALUES ($1, $2, $3, $4, $5, $6)
		`,
			logID,
			nodeID,
			port.NodeGUID,
			port.PortGUID,
			port.PortNum,
			raw,
		); err != nil {
			return fmt.Errorf("insert port %s/%d: %w", port.NodeGUID, port.PortNum, err)
		}
	}

	return nil
}

func insertNodesInfo(ctx context.Context, tx *sql.Tx, logID int64, nodeIDs map[string]int64, infos []model.NodeInfo) error {
	for _, info := range infos {
		nodeID, ok := nodeIDs[info.NodeGUID]
		if !ok {
			return fmt.Errorf("node info references unknown node %s", info.NodeGUID)
		}

		switchRaw, err := marshalMap(info.SwitchRaw)
		if err != nil {
			return fmt.Errorf("marshal switch raw %s: %w", info.NodeGUID, err)
		}
		sharpRaw, err := marshalMap(info.SharpRaw)
		if err != nil {
			return fmt.Errorf("marshal sharp raw %s: %w", info.NodeGUID, err)
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO nodes_info (
				log_id,
				node_id,
				node_guid,
				serial_number,
				part_number,
				revision,
				product_name,
				switch_raw,
				sharp_raw
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`,
			logID,
			nodeID,
			info.NodeGUID,
			nullString(info.SerialNumber),
			nullString(info.PartNumber),
			nullString(info.Revision),
			nullString(info.ProductName),
			switchRaw,
			sharpRaw,
		); err != nil {
			return fmt.Errorf("insert node info %s: %w", info.NodeGUID, err)
		}
	}

	return nil
}

func updateLogSuccess(ctx context.Context, tx *sql.Tx, logID int64, nodesCount int, portsCount int) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE logs
		SET status = 'parsed',
			nodes_count = $2,
			ports_count = $3,
			parsed_at = $4
		WHERE id = $1
	`, logID, nodesCount, portsCount, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update log success: %w", err)
	}

	return nil
}

func marshalMap(value map[string]string) ([]byte, error) {
	if value == nil {
		value = map[string]string{}
	}
	return json.Marshal(value)
}

func nullString(value string) sql.NullString {
	return sql.NullString{
		String: value,
		Valid:  value != "",
	}
}

func nullableValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func rollback(tx *sql.Tx) {
	_ = tx.Rollback()
}
