package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mdp/qrterminal/v3"

	"textbook-sync/internal/smartedu"
	"textbook-sync/internal/textbook"
)

const usage = `用法:
	textbook-sync sync     [flags]              仅同步公开元数据并生成静态索引站
  textbook-sync backfill [flags]              用官方登录态探测旧地址，一次性补录历史元数据快照
  textbook-sync login    [flags]              用官方 App 扫码登录，保存按需下载凭据
  textbook-sync download [flags]              从官方地址按需下载当前或历史版本 PDF`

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
	case "backfill":
		return runBackfill(args[1:], stdout, stderr)
	case "login":
		return runLogin(args[1:], stdout, stderr)
	case "download":
		return runDownload(args[1:], stdout, stderr)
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
	sitePath := flags.String("site", "site", "静态站点目录")
	reportPath := flags.String("report", ".sync/report.json", "同步报告")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	report, err := textbook.Run(context.Background(), textbook.SyncOptions{
		ConfigPath: *configPath, StatePath: *statePath, ChangesPath: *changesPath,
		SiteDir: *sitePath, ReportPath: *reportPath,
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

func runLogin(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(stderr)
	tokenPath := flags.String("token", "", "登录凭据文件（默认在用户配置目录，不在仓库内）")
	timeout := flags.Duration("timeout", 150*time.Second, "等待扫码确认的最长时间")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *timeout <= 0 {
		return fmt.Errorf("timeout 必须大于 0")
	}
	target := *tokenPath
	if target == "" {
		var err error
		target, err = smartedu.DefaultTokenPath()
		if err != nil {
			fmt.Fprintf(stderr, "登录失败: %v\n", err)
			return err
		}
	}
	baseCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(baseCtx, *timeout)
	defer cancel()
	client := smartedu.NewClient()
	creds, err := client.Login(ctx, smartedu.LoginOptions{
		StatusWriter: stderr,
		RenderQR: func(ticketURL string) error {
			qrterminal.GenerateHalfBlock(ticketURL, qrterminal.L, stdout)
			return nil
		},
	})
	if err != nil {
		fmt.Fprintf(stderr, "登录失败: %v\n", err)
		return err
	}
	if err := smartedu.SaveCredentials(target, creds); err != nil {
		fmt.Fprintf(stderr, "登录成功，但保存凭据失败: %v\n", err)
		return err
	}
	fmt.Fprintf(stdout, "登录成功。官方登录凭据已保存到 %s（仅当前用户可读，未写入仓库）。\n", target)
	fmt.Fprintln(stdout, "以后可用 download 子命令按需从官方地址获取当前或历史版本；凭据过期后重新运行 login 即可。")
	return nil
}

func runBackfill(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("backfill", flag.ContinueOnError)
	flags.SetOutput(stderr)
	statePath := flags.String("state", "state/catalog.json", "书目与版本元数据状态")
	changesPath := flags.String("changes", "state/changes.json", "变更事件日志")
	sitePath := flags.String("site", "site", "静态站点目录")
	reportPath := flags.String("report", ".sync/backfill.json", "历史补录报告")
	tokenPath := flags.String("token", "", "官方登录凭据文件（默认在用户配置目录）")
	workers := flags.Int("workers", 4, "并发探测数（1-16）")
	limit := flags.Int("limit", 0, "只处理前 N 本书（0 为全部；用于小规模预检）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *workers <= 0 {
		return fmt.Errorf("workers 必须大于 0")
	}
	if *limit < 0 {
		return fmt.Errorf("limit 不能为负数")
	}
	baseCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := textbook.Backfill(baseCtx, textbook.BackfillOptions{
		StatePath: *statePath, ChangesPath: *changesPath, SiteDir: *sitePath,
		ReportPath: *reportPath, TokenPath: *tokenPath, Workers: *workers, Limit: *limit,
	})
	fmt.Fprintf(stdout, "历史补录: 扫描 %d 本，探测 %d 个旧对象，发现 %d 个，新增 %d 个，已存在 %d 个，跳过当前对象 %d 个，不存在 %d 个，失败 %d 个。\n",
		report.BooksScanned, report.CandidatesProbed, report.ObjectsFound, report.HistoricalAdded,
		report.AlreadyPresent, report.CurrentObjects, report.MissingObjects, len(report.Failures))
	fmt.Fprintf(stdout, "内容变化: %v。报告: %s\n", report.Changed, *reportPath)
	for _, failure := range report.Failures {
		fmt.Fprintf(stderr, "失败 [%s %s] %s: %s\n", failure.ID, failure.Title, failure.Stage, failure.Message)
	}
	if err != nil {
		fmt.Fprintf(stderr, "历史补录中断: %v\n", err)
		return err
	}
	return nil
}

func runDownload(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("download", flag.ContinueOnError)
	flags.SetOutput(stderr)
	id := flags.String("id", "", "state/catalog.json 中的教材资源 ID")
	rawURL := flags.String("url", "", "官方 PDF 地址（与 -id 二选一）")
	version := flags.Int("version", 0, "配合 -id：0 为当前版本；1 起为快照序号（按版本从旧到新，对应目录中的第 N 个版本）")
	statePath := flags.String("state", "state/catalog.json", "元数据状态文件（配合 -id）")
	outputPath := flags.String("out", "", "输出路径（默认使用官方文件名）")
	tokenPath := flags.String("token", "", "登录凭据文件（默认用户配置目录；仅私有资源需要）")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if (*id == "" && *rawURL == "") || (*id != "" && *rawURL != "") {
		return fmt.Errorf("请且只能提供 -id 或 -url 之一")
	}
	if *version < 0 {
		return fmt.Errorf("version 不能为负数")
	}
	originalName := ""
	targetURL := strings.TrimSpace(*rawURL)
	if *id != "" {
		var err error
		targetURL, originalName, err = resolveStatePDF(*statePath, *id, *version)
		if err != nil {
			fmt.Fprintf(stderr, "下载失败: %v\n", err)
			return err
		}
	}
	out := strings.TrimSpace(*outputPath)
	if out == "" {
		out = defaultPDFName(targetURL, originalName)
	}
	baseCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := smartedu.Download(baseCtx, targetURL, out, *tokenPath, nil)
	if err != nil {
		fmt.Fprintf(stderr, "下载失败: %v\n", err)
		return err
	}
	fmt.Fprintf(stdout, "已下载官方 PDF: %s\n大小: %d 字节\nSHA-256: %s\n", result.Path, result.Bytes, result.SHA256)
	if result.Authenticated {
		fmt.Fprintln(stdout, "访问方式: 公开地址需要登录，已使用官方扫码登录态从私有资源地址获取。")
	} else {
		fmt.Fprintln(stdout, "访问方式: 公开地址。")
	}
	fmt.Fprintln(stdout, "PDF 仅保存到你指定的本地路径，未写入仓库或发布。")
	return nil
}

func resolveStatePDF(statePath, id string, version int) (pdfURL, originalName string, err error) {
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return "", "", fmt.Errorf("读取元数据状态失败: %w", err)
	}
	var state textbook.State
	if err := json.Unmarshal(raw, &state); err != nil {
		return "", "", fmt.Errorf("解析元数据状态失败: %w", err)
	}
	for _, book := range state.Books {
		if !strings.EqualFold(book.ID, id) {
			continue
		}
		if version == 0 {
			if strings.TrimSpace(book.Metadata.OfficialPDFURL) == "" {
				return "", "", fmt.Errorf("该教材没有当前官方 PDF 地址")
			}
			return book.Metadata.OfficialPDFURL, book.Metadata.OriginalPDFName, nil
		}
		if version > len(book.Versions) {
			return "", "", fmt.Errorf("该教材有 %d 个官方版本快照，version=%d 超出范围", len(book.Versions), version)
		}
		item := book.Versions[version-1]
		if strings.TrimSpace(item.SourceURL) == "" {
			return "", "", fmt.Errorf("该版本没有官方 PDF 地址")
		}
		return item.SourceURL, "", nil
	}
	return "", "", fmt.Errorf("状态文件中没有资源 %s", id)
}

func defaultPDFName(rawURL, originalName string) string {
	name := strings.TrimSpace(originalName)
	if name == "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			name = filepath.Base(parsed.Path)
			if decoded, err := url.PathUnescape(name); err == nil {
				name = decoded
			}
		}
	}
	name = strings.ReplaceAll(name, "\\", "_")
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == "/" {
		return "textbook.pdf"
	}
	return name
}
