package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jonakote/genesis/genesis-engine/internal/identity"
	"github.com/jonakote/genesis/genesis-engine/internal/store"
	"github.com/jonakote/genesis/genesis-engine/internal/taskgraph"
	"golang.org/x/term"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runWithIO(ctx, args, os.Stdin, stdout, stderr)
}

func runWithIO(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "init-org":
		return runInitOrg(ctx, args[1:], stdout, stderr)
	case "bootstrap":
		return runBootstrap(ctx, args[1:], stdin, stdout, stderr)
	case "account-create":
		return runAccountCreate(ctx, args[1:], stdin, stdout, stderr)
	case "invite-create":
		return runInviteCreate(ctx, args[1:], stdout, stderr)
	case "serve":
		return runServe(ctx, args[1:], stdout, stderr)
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: genesisd <init-org|bootstrap|account-create|invite-create|serve> [flags]")
}

func runInitOrg(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init-org", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home := flags.String("home", "", "Genesis data root directory")
	orgID := flags.String("org-id", "", "org identifier (letters, digits, '_' and '-')")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *home == "" || *orgID == "" {
		fmt.Fprintln(stderr, "usage: genesisd init-org --home <path> --org-id <id>")
		return 2
	}
	org, err := store.OpenOrg(ctx, *home, *orgID)
	if err != nil {
		fmt.Fprintf(stderr, "initialize org: %v\n", err)
		return 1
	}
	if err := org.Close(); err != nil {
		fmt.Fprintf(stderr, "close org store: %v\n", err)
		return 1
	}
	if notice := org.RecoveryNotice(); notice != "" {
		fmt.Fprintf(stderr, "warning: %s\n", notice)
	}
	fmt.Fprintf(stdout, "org ready: %s\n", *orgID)
	return 0
}

func runBootstrap(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if rejectPasswordFlag(args, stderr) {
		return 2
	}
	flags := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home := flags.String("home", "", "Genesis data root directory")
	email := flags.String("email", "", "initial owner's email address")
	orgName := flags.String("org-name", "", "initial organization name")
	passwordStdin := flags.Bool("password-stdin", false, "read and confirm password from stdin (two lines)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *home == "" || *email == "" || *orgName == "" {
		fmt.Fprintln(stderr, "usage: genesisd bootstrap --home <path> --email <email> --org-name <name> [--password-stdin]")
		return 2
	}
	password, err := readConfirmedPassword(stdin, stderr, *passwordStdin)
	if err != nil {
		fmt.Fprintf(stderr, "read password: %v\n", err)
		return 2
	}
	s, err := identity.Open(ctx, *home)
	if err != nil {
		fmt.Fprintf(stderr, "open identity store: %v\n", err)
		return 1
	}
	defer s.Close()
	user, org, err := s.Bootstrap(ctx, *email, password, *orgName)
	if err != nil {
		fmt.Fprintf(stderr, "bootstrap failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "bootstrap complete: owner=%s organization=%s\n", user.ID, org.ID)
	return 0
}

func runAccountCreate(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if rejectPasswordFlag(args, stderr) {
		return 2
	}
	flags := flag.NewFlagSet("account-create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home := flags.String("home", "", "Genesis data root directory")
	email := flags.String("email", "", "account email address (operator-attested for self-host use)")
	passwordStdin := flags.Bool("password-stdin", false, "read and confirm password from stdin (two lines)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *home == "" || *email == "" {
		fmt.Fprintln(stderr, "usage: genesisd account-create --home <path> --email <email> [--password-stdin]")
		return 2
	}
	password, err := readConfirmedPassword(stdin, stderr, *passwordStdin)
	if err != nil {
		fmt.Fprintf(stderr, "read password: %v\n", err)
		return 2
	}
	s, err := identity.Open(ctx, *home)
	if err != nil {
		fmt.Fprintf(stderr, "open identity store: %v\n", err)
		return 1
	}
	defer s.Close()
	user, err := s.CreateLocalAccount(ctx, *email, password)
	if err != nil {
		fmt.Fprintf(stderr, "create account: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "account created: user=%s\n", user.ID)
	return 0
}

func runInviteCreate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("invite-create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home := flags.String("home", "", "Genesis data root directory")
	orgID := flags.String("org-id", "", "organization ID")
	actorID := flags.String("actor-id", "", "owner/admin user ID creating the invitation")
	email := flags.String("email", "", "invitee's verified account email")
	role := flags.String("role", "member", "invitation role: member or admin")
	baseURL := flags.String("base-url", "", "absolute Genesis URL used to construct the invitation link")
	ttl := flags.Duration("ttl", identity.DefaultInvitationLifetime, "invitation lifetime (maximum 30 days)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *home == "" || *orgID == "" || *actorID == "" || *email == "" || *baseURL == "" {
		fmt.Fprintln(stderr, "usage: genesisd invite-create --home <path> --org-id <id> --actor-id <user-id> --email <email> --base-url <url> [--role member|admin] [--ttl 168h]")
		return 2
	}
	linkBase, err := validateBaseURL(*baseURL)
	if err != nil {
		fmt.Fprintf(stderr, "invalid base URL: %v\n", err)
		return 2
	}
	s, err := identity.Open(ctx, *home)
	if err != nil {
		fmt.Fprintf(stderr, "open identity store: %v\n", err)
		return 1
	}
	defer s.Close()
	inv, token, err := s.CreateInvitation(ctx, *actorID, *orgID, *email, *role, *ttl)
	if err != nil {
		fmt.Fprintf(stderr, "create invitation: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Invitation link (single-use; share privately): %s/#invite=%s\n", strings.TrimRight(linkBase, "/"), url.QueryEscape(token))
	fmt.Fprintf(stderr, "created invitation %s; expires %s\n", inv.ID, inv.ExpiresAt.UTC().Format(time.RFC3339))
	return 0
}

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	home := flags.String("home", "", "Genesis data root directory")
	addr := flags.String("addr", "127.0.0.1:8081", "HTTP API listen address (use a TLS reverse proxy for non-loopback deployments)")
	allowInsecureLoopbackHTTP := flags.Bool("allow-insecure-loopback-http", false, "allow insecure HTTP only when binding to loopback (local testing only)")
	demoMode := flags.Bool("demo-mode", false, "enable the unauthenticated local preview (requires loopback HTTP)")
	workerAdapterCmd := flags.String("worker-adapter-cmd", "", "absolute path to a trusted local executable that runs one task-graph step per invocation (NOT sandboxed; receives JSON on stdin, returns stdout, no inherited environment; do not use for untrusted or multi-tenant workloads)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *home == "" {
		fmt.Fprintln(stderr, "usage: genesisd serve --home <path> [--addr 127.0.0.1:8081] [--allow-insecure-loopback-http] [--demo-mode] [--worker-adapter-cmd /abs/path]")
		return 2
	}
	if *demoMode {
		if !*allowInsecureLoopbackHTTP {
			fmt.Fprintln(stderr, "demo mode requires --allow-insecure-loopback-http and loopback binding")
			return 2
		}
		if err := validateServeAddress(*addr, true); err != nil {
			fmt.Fprintf(stderr, "demo mode requires loopback binding: %v\n", err)
			return 2
		}
	} else if err := validateServeAddress(*addr, *allowInsecureLoopbackHTTP); err != nil {
		fmt.Fprintf(stderr, "invalid serve address: %v\n", err)
		return 2
	}
	if *workerAdapterCmd != "" && !filepath.IsAbs(*workerAdapterCmd) {
		fmt.Fprintln(stderr, "--worker-adapter-cmd must be an absolute path")
		return 2
	}
	if *workerAdapterCmd != "" && *demoMode {
		fmt.Fprintln(stderr, "--worker-adapter-cmd cannot be used with --demo-mode")
		return 2
	}
	if *workerAdapterCmd != "" && !isLoopbackServeAddress(*addr) {
		fmt.Fprintln(stderr, "--worker-adapter-cmd requires a loopback listen address")
		return 2
	}
	oidcIssuers, err := identity.ParseOIDCIssuersConfig(os.Getenv("GENESIS_OIDC_PROVIDERS"))
	if err != nil {
		fmt.Fprintf(stderr, "invalid OIDC provider configuration: %v\n", err)
		return 2
	}
	s, err := identity.Open(ctx, *home)
	if err != nil {
		fmt.Fprintf(stderr, "open identity store: %v\n", err)
		return 1
	}
	defer s.Close()
	var demoUser identity.User
	if *demoMode {
		demoUser, err = s.EnsureDemoWorkspace(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "initialize local demo workspace: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "Unauthenticated local demo mode enabled")
	}
	var oidcService *identity.OIDCService
	if len(oidcIssuers) != 0 {
		oidcService = &identity.OIDCService{Issuers: oidcIssuers}
	}
	var taskGraphExecutor taskgraph.Executor
	if *workerAdapterCmd != "" {
		taskGraphExecutor = taskgraph.NewRunner(&taskgraph.CommandAdapter{Path: *workerAdapterCmd})
		fmt.Fprintf(stdout, "Task graph execution enabled via worker adapter: %s\n", *workerAdapterCmd)
	}
	server := &http.Server{Addr: *addr, Handler: identity.NewHandler(s, identity.HandlerOptions{OIDC: oidcService, AllowInsecureLoopbackHTTP: *allowInsecureLoopbackHTTP, DemoMode: *demoMode, DemoUser: demoUser, TaskGraphExecutor: taskGraphExecutor}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	fmt.Fprintf(stdout, "Genesis listening on %s\n", *addr)
	err = server.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "HTTP server: %v\n", err)
		return 1
	}
	return 0
}

func readConfirmedPassword(stdin io.Reader, stderr io.Writer, passwordStdin bool) (string, error) {
	var first, second []byte
	if passwordStdin {
		reader := bufio.NewReader(stdin)
		var err error
		first, err = readLine(reader)
		if err != nil {
			return "", err
		}
		second, err = readLine(reader)
		if err != nil {
			zeroBytes(first)
			return "", err
		}
	} else {
		file, ok := stdin.(*os.File)
		if !ok || !term.IsTerminal(int(file.Fd())) {
			return "", errors.New("password requires a terminal or explicit --password-stdin")
		}
		fmt.Fprint(stderr, "Password: ")
		var err error
		first, err = term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stderr, "Confirm password: ")
		second, err = term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			zeroBytes(first)
			return "", err
		}
	}
	if string(first) != string(second) {
		zeroBytes(first)
		zeroBytes(second)
		return "", errors.New("passwords do not match")
	}
	password := string(first)
	zeroBytes(first)
	zeroBytes(second)
	return password, nil
}

const maxPasswordInputBytes = 1024

func readLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		zeroBytes(line)
		return nil, errors.New("password input line exceeds the 1024-byte limit")
	}
	if err != nil && len(line) == 0 {
		return nil, err
	}
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	if len(line) > maxPasswordInputBytes {
		zeroBytes(line)
		return nil, errors.New("password input line exceeds the 1024-byte limit")
	}
	return append([]byte(nil), line...), nil
}
func rejectPasswordFlag(args []string, stderr io.Writer) bool {
	for _, arg := range args {
		if arg == "--password" || strings.HasPrefix(arg, "--password=") {
			fmt.Fprintln(stderr, "password flags are not accepted; use a terminal or --password-stdin")
			return true
		}
	}
	return false
}
func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
func validateBaseURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("must be an absolute URL without credentials, query, or fragment")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("scheme must be https or http")
	}
	if u.Scheme == "http" && !isLocalHost(u.Hostname()) {
		return "", errors.New("non-loopback invitation links require HTTPS")
	}
	return strings.TrimRight(raw, "/"), nil
}
func isLocalHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackServeAddress(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && isLocalHost(host)
}

func validateServeAddress(addr string, allowInsecureLoopback bool) error {
	if !allowInsecureLoopback {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("address must be host:port: %w", err)
	}
	if !isLocalHost(host) {
		return errors.New("insecure HTTP is allowed only on a loopback address")
	}
	return nil
}
