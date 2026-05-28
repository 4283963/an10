package cmd

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"scout/graph"
	"scout/parser"
)

type ScanOptions struct {
	Dir        string
	ShowMatrix bool
	OutputJSON bool
}

func Scan(args []string) error {
	opts := &ScanOptions{}

	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	fs.StringVar(&opts.Dir, "dir", "./k8s_configs", "Kubernetes YAML 配置目录")
	fs.BoolVar(&opts.ShowMatrix, "matrix", false, "同时显示邻接矩阵")
	fs.BoolVar(&opts.OutputJSON, "json", false, "输出 JSON 格式")

	fs.Usage = func() {
		fmt.Println("Usage: scout scan [options]")
		fmt.Println()
		fmt.Println("扫描 Kubernetes 部署配置，分析微服务依赖关系")
		fmt.Println()
		fmt.Println("Options:")
		fs.PrintDefaults()
		fmt.Println()
		fmt.Println("Example:")
		fmt.Println("  scout scan --dir ./k8s_configs")
		fmt.Println("  scout scan --dir ./k8s_configs --matrix")
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	if opts.Dir == "" {
		opts.Dir = "./k8s_configs"
	}

	absDir, err := filepath.Abs(opts.Dir)
	if err != nil {
		return fmt.Errorf("解析目录路径失败: %w", err)
	}

	if _, err := os.Stat(absDir); os.IsNotExist(err) {
		return fmt.Errorf("目录不存在: %s", absDir)
	}

	fmt.Printf("正在扫描目录: %s\n", absDir)
	fmt.Println()

	resources, dependencies, err := parser.ParseYAMLDir(absDir)
	if err != nil {
		return fmt.Errorf("解析 YAML 失败: %w", err)
	}

	g := graph.Build(resources, dependencies)

	if opts.OutputJSON {
		return printJSON(g)
	}

	g.PrintASCII()

	if opts.ShowMatrix {
		g.PrintMatrix()
	}

	return nil
}

func printJSON(g *graph.Graph) error {
	fmt.Println("{")
	fmt.Println("  \"nodes\": [")

	first := true
	for name, node := range g.Nodes {
		if !first {
			fmt.Println(",")
		}
		first = false
		fmt.Printf("    {")
		fmt.Printf("\"name\": %q, ", name)
		fmt.Printf("\"kind\": %q, ", node.Kind)
		fmt.Printf("\"namespace\": %q, ", node.Namespace)
		fmt.Printf("\"in_degree\": %d, ", len(node.Incoming))
		fmt.Printf("\"out_degree\": %d", len(node.Outgoing))
		fmt.Printf("}")
	}
	fmt.Println()
	fmt.Println("  ],")
	fmt.Println("  \"edges\": [")

	first = true
	for _, edge := range g.Edges {
		if !first {
			fmt.Println(",")
		}
		first = false
		fmt.Printf("    {\"from\": %q, \"to\": %q}", edge[0], edge[1])
	}
	fmt.Println()
	fmt.Println("  ]")
	fmt.Println("}")

	return nil
}
