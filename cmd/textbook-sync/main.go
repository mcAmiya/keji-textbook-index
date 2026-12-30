package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"textbook-sync/internal/textbook"
)

const usage = `用法:
	textbook-sync sync  [flags]  仅同步公开元数据与变更记录（不构建网页，不访问登录接口）
	textbook-sync build [flags]  从已提交的元数据与 gh-pages 网页模板编译静态站点`

func main() {
	if err := execute(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}

func execute(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return fmt.Errorf("missing command")
	}
	switch args[0] {
	case "sync":
		return runSync(args[1:], stdout, stderr)
	case "build":
		return runBuild(args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runSync(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "config.json", "配置文件")
	statePath := flags.String("state", "state/catalog.json", "书目与版本元数据状态")
	changesPath := flags.String("changes", "state/changes.json", "变更事件日志")
	reportPath := flags.String("report", ".sync/report.json", "同步报告")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	report, err := textbook.Run(context.Background(), textbook.SyncOptions{
		ConfigPath: *configPath, StatePath: *statePath, ChangesPath: *changesPath,
		ReportPath: *reportPath,
	})
	if report != nil {
		fmt.Fprintf(stdout, "同步结果: 新增书目 %d，新版本 %d，元数据更新 %d，未变化 %d，下架 %d，恢复 %d，失败 %d。\n",
			report.Counts.NewBooks, report.Counts.UpdatedVersions, report.Counts.MetadataChanged,
			report.Counts.Unchanged, report.Counts.Withdrawn, report.Counts.Restored, report.Counts.Failures)
		fmt.Fprintf(stdout, "内容变化: %v。报告: %s\n", report.Changed, *reportPath)
	}
	if err != nil {
		fmt.Fprintf(stderr, "同步失败: %v\n", err)
		return err
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(stderr, "警告: %s\n", warning)
	}
	return nil
}

func runBuild(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	flags.SetOutput(stderr)
	statePath := flags.String("state", "state/catalog.json", "已提交的元数据快照")
	changesPath := flags.String("changes", "state/changes.json", "已提交的变更日志")
	templateDir := flags.String("site", "site", "gh-pages 网页模板所在目录")
	outDir := flags.String("out", "dist", "编译输出目录")
	signingKeyFile := flags.String("signing-key-file", "", "Ed25519 目录签名私钥文件（不填则只生成普通静态站点）")
	signingKeyID := flags.String("signing-key-id", textbook.DefaultCatalogSigningKeyID, "目录签名密钥 ID")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	var buildErr error
	if *signingKeyFile == "" {
		buildErr = textbook.BuildSite(*statePath, *changesPath, *templateDir, *outDir)
	} else {
		seed, err := textbook.ReadCatalogSigningKey(*signingKeyFile)
		if err != nil {
			fmt.Fprintf(stderr, "构建失败: %v\n", err)
			return err
		}
		signer := textbook.SiteSigner{KeyID: *signingKeyID, Seed: seed}
		buildErr = textbook.BuildSignedSite(*statePath, *changesPath, *templateDir, *outDir, signer)
	}
	if buildErr != nil {
		fmt.Fprintf(stderr, "构建失败: %v\n", buildErr)
		return buildErr
	}
	if *signingKeyFile == "" {
		fmt.Fprintf(stdout, "静态站点已构建到 %s（未签名；只读取已提交的元数据，不访问官方接口）。\n", *outDir)
	} else {
		fmt.Fprintf(stdout, "已签名静态站点已构建到 %s（签名密钥 ID %s；只读取已提交的元数据，不访问官方接口）。\n", *outDir, *signingKeyID)
	}
	return nil
}
