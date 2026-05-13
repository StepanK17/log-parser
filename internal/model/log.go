package model

type ParsedLog struct {
	Nodes     []Node
	Ports     []Port
	NodesInfo []NodeInfo
}

type LogMeta struct {
	ID         int64   `json:"id"`
	SourcePath string  `json:"source_path"`
	Status     string  `json:"status"`
	Error      *string `json:"error,omitempty"`
	NodesCount int     `json:"nodes_count"`
	PortsCount int     `json:"ports_count"`
	CreatedAt  string  `json:"created_at"`
	ParsedAt   *string `json:"parsed_at,omitempty"`
}

type Node struct {
	ID              int64  `json:"id,omitempty"`
	LogID           int64  `json:"log_id,omitempty"`
	NodeGUID        string `json:"node_guid"`
	NodeDesc        string `json:"node_desc"`
	NodeType        int    `json:"node_type"`
	NumPorts        int    `json:"num_ports"`
	ClassVersion    int    `json:"class_version"`
	BaseVersion     int    `json:"base_version"`
	SystemImageGUID string `json:"system_image_guid"`
	PortGUID        string `json:"port_guid"`
}

type Port struct {
	ID       int64             `json:"id,omitempty"`
	LogID    int64             `json:"log_id,omitempty"`
	NodeID   int64             `json:"node_id,omitempty"`
	NodeGUID string            `json:"node_guid"`
	PortGUID string            `json:"port_guid"`
	PortNum  int               `json:"port_num"`
	Raw      map[string]string `json:"raw,omitempty"`
}

type NodeInfo struct {
	ID           int64             `json:"id,omitempty"`
	LogID        int64             `json:"log_id,omitempty"`
	NodeID       int64             `json:"node_id,omitempty"`
	NodeGUID     string            `json:"node_guid"`
	SerialNumber string            `json:"serial_number,omitempty"`
	PartNumber   string            `json:"part_number,omitempty"`
	Revision     string            `json:"revision,omitempty"`
	ProductName  string            `json:"product_name,omitempty"`
	SwitchRaw    map[string]string `json:"switch_raw,omitempty"`
	SharpRaw     map[string]string `json:"sharp_raw,omitempty"`
}

type NodeDetails struct {
	Node Node      `json:"node"`
	Info *NodeInfo `json:"info,omitempty"`
}

type Topology struct {
	LogID int64          `json:"log_id"`
	Nodes []Node         `json:"nodes"`
	Ports []TopologyPort `json:"ports"`
	Edges []TopologyEdge `json:"edges"`
}

type TopologyPort struct {
	ID       int64  `json:"id"`
	NodeID   int64  `json:"node_id"`
	NodeGUID string `json:"node_guid"`
	PortGUID string `json:"port_guid"`
	PortNum  int    `json:"port_num"`
}

type TopologyEdge struct {
	SourcePortID int64 `json:"source_port_id"`
	TargetPortID int64 `json:"target_port_id"`
}
