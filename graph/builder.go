package graph

import (
	"fmt"
	"sort"
	"strings"

	"scout/parser"
)

const (
	ansiReset   = "\033[0m"
	ansiBold    = "\033[1m"
	ansiRed     = "\033[31m"
	ansiYellow  = "\033[33m"
	ansiGreen   = "\033[32m"
)

type Node struct {
	Name        string
	Namespace   string
	Kind        string
	Service     *parser.Service
	Deployment  *parser.Deployment
	Incoming    []*Node
	Outgoing    []*Node
}

type Graph struct {
	Nodes map[string]*Node
	Edges [][2]string
}

func isExternallyExposed(node *Node) bool {
	if node == nil || node.Service == nil {
		return false
	}
	svcType := strings.ToUpper(node.Service.Type)
	return svcType == "LOADBALANCER" || svcType == "NODEPORT"
}

func hasNoInternalCallers(node *Node) bool {
	if node == nil {
		return true
	}
	if node.Incoming == nil || len(node.Incoming) == 0 {
		return true
	}
	return false
}

func Build(resources *parser.K8sResources, dependencies []parser.Dependency) *Graph {
	g := &Graph{
		Nodes: make(map[string]*Node),
		Edges: make([][2]string, 0),
	}

	getOrCreateNode := func(name string) *Node {
		if node, exists := g.Nodes[name]; exists {
			return node
		}
		node := &Node{
			Name:     name,
			Incoming: make([]*Node, 0),
			Outgoing: make([]*Node, 0),
		}
		g.Nodes[name] = node
		return node
	}

	if resources != nil {
		if resources.Services != nil {
			for i := range resources.Services {
				svc := &resources.Services[i]
				name := svc.Name
				node := getOrCreateNode(name)
				node.Namespace = svc.Namespace
				node.Kind = "Service"
				node.Service = svc
			}
		}

		if resources.Deployments != nil {
			for i := range resources.Deployments {
				dep := &resources.Deployments[i]
				name := dep.Name
				node := getOrCreateNode(name)
				node.Namespace = dep.Namespace
				node.Kind = "Deployment"
				node.Deployment = dep
			}
		}
	}

	knownNames := make([]string, 0, len(g.Nodes))
	for name := range g.Nodes {
		knownNames = append(knownNames, name)
	}

	findNode := func(name string) (*Node, bool) {
		if node, exists := g.Nodes[name]; exists {
			return node, true
		}
		for _, known := range knownNames {
			if strings.HasPrefix(known, name) || strings.HasPrefix(name, known) {
				return g.Nodes[known], true
			}
		}
		return nil, false
	}

	edgeSet := make(map[string]bool)
	if dependencies != nil {
		for _, dep := range dependencies {
			fromName := dep.From
			toName := dep.To

			if toNode, toExists := findNode(dep.To); toExists {
				toName = toNode.Name
			}

			edgeKey := fromName + "->" + toName
			if edgeSet[edgeKey] {
				continue
			}
			edgeSet[edgeKey] = true

			from := getOrCreateNode(fromName)
			to := getOrCreateNode(toName)

			if from.Kind == "" {
				from.Kind = "Unknown"
			}
			if to.Kind == "" {
				to.Kind = "Unknown"
			}

			from.Outgoing = append(from.Outgoing, to)
			to.Incoming = append(to.Incoming, from)
			g.Edges = append(g.Edges, [2]string{fromName, toName})
		}
	}

	return g
}

func (g *Graph) PrintASCII() {
	fmt.Println()
	fmt.Println("=== 微服务依赖拓扑图 ===")
	fmt.Println()

	nodes := g.getSortedNodes()
	if len(nodes) == 0 {
		fmt.Println("  (未发现任何微服务)")
		fmt.Println()
		return
	}

	g.printHeader(nodes)
	fmt.Println()

	rootNodes := g.findRootNodes(nodes)
	printed := make(map[string]bool)

	for _, root := range rootNodes {
		g.printTree(root, "", true, printed)
	}

	for _, node := range nodes {
		if !printed[node.Name] {
			g.printTree(node, "", true, printed)
		}
	}

	fmt.Println()
	g.printLegend(nodes)
	fmt.Println()
	g.printStatistics()
}

func (g *Graph) getSortedNodes() []*Node {
	if g == nil || g.Nodes == nil {
		return []*Node{}
	}
	nodes := make([]*Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if n != nil {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Name < nodes[j].Name
	})
	return nodes
}

func (g *Graph) findRootNodes(nodes []*Node) []*Node {
	roots := make([]*Node, 0)
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.Incoming == nil {
			n.Incoming = make([]*Node, 0)
		}
		if len(n.Incoming) == 0 {
			roots = append(roots, n)
		}
	}
	return roots
}

func (g *Graph) printHeader(nodes []*Node) {
	svcCount := 0
	depCount := 0
	unknownCount := 0
	for _, n := range nodes {
		if n == nil {
			continue
		}
		switch n.Kind {
		case "Service":
			svcCount++
		case "Deployment":
			depCount++
		default:
			unknownCount++
		}
	}

	edgeCount := 0
	if g != nil && g.Edges != nil {
		edgeCount = len(g.Edges)
	}

	fmt.Printf("  总节点数: %d (Service: %d, Deployment: %d, 未知: %d)\n",
		len(nodes), svcCount, depCount, unknownCount)
	fmt.Printf("  依赖边数: %d\n", edgeCount)
}

func (g *Graph) printTree(node *Node, prefix string, isLast bool, printed map[string]bool) {
	if node == nil || printed == nil {
		return
	}
	if printed[node.Name] {
		return
	}
	printed[node.Name] = true

	var connector string
	var nextPrefix string

	if prefix == "" {
		connector = "● "
		nextPrefix = "  "
	} else if isLast {
		connector = "└── "
		nextPrefix = prefix + "    "
	} else {
		connector = "├── "
		nextPrefix = prefix + "│   "
	}

	nodeSymbol := g.getNodeSymbol(node)
	nodeInfo := g.getNodeInfo(node)

	fmt.Printf("%s%s%s%s\n", prefix, connector, nodeSymbol, nodeInfo)

	if node.Outgoing == nil {
		node.Outgoing = make([]*Node, 0)
	}

	sortedOutgoing := make([]*Node, 0, len(node.Outgoing))
	for _, out := range node.Outgoing {
		if out != nil {
			sortedOutgoing = append(sortedOutgoing, out)
		}
	}
	sort.Slice(sortedOutgoing, func(i, j int) bool {
		return sortedOutgoing[i].Name < sortedOutgoing[j].Name
	})

	for i, child := range sortedOutgoing {
		childIsLast := (i == len(sortedOutgoing)-1)
		if printed[child.Name] {
			var cycleConnector string
			if childIsLast {
				cycleConnector = "└── "
			} else {
				cycleConnector = "├── "
			}
			fmt.Printf("%s%s%s  %s (已显示，循环引用)\n",
				nextPrefix, cycleConnector, g.getNodeSymbol(child), child.Name)
			continue
		}
		g.printTree(child, nextPrefix, childIsLast, printed)
	}
}

func (g *Graph) getNodeSymbol(node *Node) string {
	if node == nil {
		return "[?] "
	}
	switch node.Kind {
	case "Service":
		return "[S] "
	case "Deployment":
		return "[D] "
	default:
		return "[?] "
	}
}

func (g *Graph) getNodeInfo(node *Node) string {
	if node == nil {
		return "(nil)"
	}

	isUnusedExposed := isExternallyExposed(node) && hasNoInternalCallers(node)

	name := node.Name
	if isUnusedExposed {
		name = ansiBold + name + ansiReset
	}

	info := name

	extra := make([]string, 0)
	if node.Deployment != nil {
		if node.Deployment.Containers != nil && len(node.Deployment.Containers) > 0 {
			extra = append(extra, fmt.Sprintf("%d个容器", len(node.Deployment.Containers)))
		}
	}
	if node.Service != nil {
		if node.Service.Type != "" {
			extra = append(extra, fmt.Sprintf("类型:%s", node.Service.Type))
		}
		if node.Service.Ports != nil && len(node.Service.Ports) > 0 {
			ports := make([]string, 0, len(node.Service.Ports))
			for _, p := range node.Service.Ports {
				ports = append(ports, fmt.Sprintf("%d", p))
			}
			extra = append(extra, fmt.Sprintf("端口:%s", strings.Join(ports, ",")))
		}
	}

	if len(extra) > 0 {
		info += fmt.Sprintf(" (%s)", strings.Join(extra, ", "))
	}

	if node.Outgoing != nil && len(node.Outgoing) > 0 {
		info += fmt.Sprintf(" → %d个依赖", len(node.Outgoing))
	}

	if isUnusedExposed {
		info += fmt.Sprintf("  %s⚠️  暴露未使用%s", ansiRed+ansiBold, ansiReset)
	}

	return info
}

func (g *Graph) printLegend(nodes []*Node) {
	fmt.Println("图例:")
	fmt.Println("  [S] - Service")
	fmt.Println("  [D] - Deployment")
	fmt.Println("  [?] - 未找到对应定义的服务")
	fmt.Println("  ●   - 根节点 (无入边)")
	fmt.Println("  →   - 调用方向")
	fmt.Printf("  %s⚠️%s  - %s暴露未使用的安全隐患%s\n", ansiRed+ansiBold, ansiReset, ansiRed+ansiBold, ansiReset)
}

func (g *Graph) printStatistics() {
	if g == nil {
		return
	}

	hasCycle := g.detectCycle()

	fmt.Println()
	fmt.Println("=== 网络安全分析 ===")
	fmt.Printf("  循环依赖: %s\n", g.formatStatus(hasCycle))

	inDegreeZero := 0
	outDegreeZero := 0
	unusedExposed := make([]*Node, 0)
	if g.Nodes != nil {
		for _, node := range g.Nodes {
			if node == nil {
				continue
			}
			if node.Incoming == nil || len(node.Incoming) == 0 {
				inDegreeZero++
			}
			if node.Outgoing == nil || len(node.Outgoing) == 0 {
				outDegreeZero++
			}
			if isExternallyExposed(node) && hasNoInternalCallers(node) {
				unusedExposed = append(unusedExposed, node)
			}
		}
	}
	fmt.Printf("  入口服务 (无入边): %d\n", inDegreeZero)
	fmt.Printf("  末端服务 (无出边): %d\n", outDegreeZero)

	if len(unusedExposed) > 0 {
		fmt.Println()
		fmt.Printf("  %s%s⚠️  严重安全隐患: 发现 %d 个暴露但未被内部使用的服务%s\n",
			ansiRed, ansiBold, len(unusedExposed), ansiReset)
		for _, node := range unusedExposed {
			svcType := ""
			if node.Service != nil {
				svcType = node.Service.Type
			}
			fmt.Printf("    - %s%s%s (%s) - 无任何内部调用，但配置了外网访问\n",
				ansiBold, node.Name, ansiReset, svcType)
		}
	}

	if g.Edges != nil && len(g.Edges) > 0 {
		fmt.Println()
		fmt.Println("依赖边列表:")
		for _, edge := range g.Edges {
			fmt.Printf("  %s → %s\n", edge[0], edge[1])
		}
	}
}

func (g *Graph) formatStatus(hasIssue bool) string {
	if hasIssue {
		return "⚠️  存在"
	}
	return "✓ 不存在"
}

func (g *Graph) detectCycle() bool {
	if g == nil || g.Nodes == nil {
		return false
	}

	visited := make(map[string]bool)
	recStack := make(map[string]bool)

	var dfs func(string) bool
	dfs = func(node string) bool {
		visited[node] = true
		recStack[node] = true

		n, exists := g.Nodes[node]
		if !exists || n == nil {
			recStack[node] = false
			return false
		}

		if n.Outgoing == nil {
			n.Outgoing = make([]*Node, 0)
		}

		for _, neighbor := range n.Outgoing {
			if neighbor == nil {
				continue
			}
			if !visited[neighbor.Name] {
				if dfs(neighbor.Name) {
					return true
				}
			} else if recStack[neighbor.Name] {
				return true
			}
		}

		recStack[node] = false
		return false
	}

	for name := range g.Nodes {
		if !visited[name] {
			if dfs(name) {
				return true
			}
		}
	}

	return false
}

func (g *Graph) PrintMatrix() {
	fmt.Println()
	fmt.Println("=== 依赖邻接矩阵 ===")
	fmt.Println()

	nodes := g.getSortedNodes()
	if len(nodes) == 0 {
		fmt.Println("  (无数据)")
		fmt.Println()
		return
	}

	edgeMap := make(map[[2]string]bool)
	if g.Edges != nil {
		for _, edge := range g.Edges {
			edgeMap[[2]string{edge[0], edge[1]}] = true
		}
	}

	nameLen := 12
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if len(n.Name) > nameLen {
			nameLen = len(n.Name)
		}
	}

	header := fmt.Sprintf("%-*s |", nameLen, "From \\ To")
	for _, n := range nodes {
		if n == nil {
			continue
		}
		header += fmt.Sprintf(" %-*s", min(8, nameLen), truncate(n.Name, 8))
	}
	fmt.Println(header)
	fmt.Println(strings.Repeat("-", len(header)))

	for _, from := range nodes {
		if from == nil {
			continue
		}
		row := fmt.Sprintf("%-*s |", nameLen, truncate(from.Name, nameLen))
		for _, to := range nodes {
			if to == nil {
				continue
			}
			if edgeMap[[2]string{from.Name, to.Name}] {
				row += "  " + fmt.Sprintf("%-*s", min(8, nameLen), "→")
			} else {
				row += "  " + fmt.Sprintf("%-*s", min(8, nameLen), ".")
			}
		}
		fmt.Println(row)
	}
	fmt.Println()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
