package main

import (
	"fmt"
	"os"

	"scout/cmd"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	subcommand := os.Args[1]
	args := os.Args[2:]

	switch subcommand {
	case "scan":
		if err := cmd.Scan(args); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", subcommand)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("scout - 网络安全微服务依赖分析工具")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  scout <command> [options]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  scan    扫描 Kubernetes 配置，分析微服务依赖关系")
	fmt.Println("  help    显示帮助信息")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  scout scan --dir ./k8s_configs")
	fmt.Println("  scout scan --dir ./k8s_configs --matrix")
	fmt.Println()
}
