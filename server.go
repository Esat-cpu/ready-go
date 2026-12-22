package main

import (
	"embed"
	"flag"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type App struct {
	Room *Room

	Sessions  map[string]Session
	sessionMu sync.Mutex

	templates *template.Template

	adminCode    string
	adminSession string

	quizzes   []Quiz
	quizzesMu sync.RWMutex

	port         int
	configuredIP string

	loginLimits   map[string]*TokenBucket
	loginLimitsMu sync.Mutex
}

func (a *App) GetQuiz(id int) (*Quiz, bool) {
	a.quizzesMu.RLock()
	defer a.quizzesMu.RUnlock()

	for i := range a.quizzes {
		if a.quizzes[i].ID == id {
			return &a.quizzes[i], true
		}
	}

	return nil, false
}

// AddQuiz assigns the next free ID to a validated quiz file and adds it for this run.
func (a *App) AddQuiz(qf quizFile) Quiz {
	a.quizzesMu.Lock()
	defer a.quizzesMu.Unlock()

	quiz := qf.toQuiz(nextQuizID(a.quizzes))
	a.quizzes = append(a.quizzes, quiz)

	return quiz
}

func (a *App) ClearLoginLimits() {
	a.loginLimitsMu.Lock()
	defer a.loginLimitsMu.Unlock()

	for ip, bucket := range a.loginLimits {
		if uint(time.Since(bucket.tokenUpdate)/bucket.interval) >= bucket.maxTokens {
			delete(a.loginLimits, ip)
		}
	}
}

type quizValue []string

func (v *quizValue) String() string {
	return strings.Join(*v, ",")
}

func (v *quizValue) Set(s string) error {
	*v = append(*v, s)
	return nil
}

type serverConfig struct {
	addr         string
	port         int
	configuredIP string
	quizzes      []string
}

func parseServerConfig(args []string) (conf serverConfig) {
	defaultAddr := ":8080"
	if envPort := strings.TrimSpace(os.Getenv("PORT")); envPort != "" {
		if _, err := strconv.Atoi(envPort); err == nil {
			defaultAddr = ":" + envPort
		} else {
			defaultAddr = envPort
		}
	}

	defaultIP := strings.TrimSpace(os.Getenv("QUIZ_IP"))

	flagSet := flag.NewFlagSet("ready-go", flag.ExitOnError)

	addrFlag := flagSet.String("addr", defaultAddr, "HTTP listen address (e.g. :8080)")
	ipFlag := flagSet.String("ip", defaultIP, "Local IPv4 address to advertise in the join QR code")

	var quizzes quizValue
	flagSet.Var(&quizzes, "quiz", "Quiz `json_file` to add (can be repeated)")

	flagSet.Parse(args)

	conf.addr = strings.TrimSpace(*addrFlag)
	if conf.addr == "" {
		conf.addr = ":8080"
	}

	conf.port = 8080
	if _, portStr, err := net.SplitHostPort(conf.addr); err == nil {
		if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
			conf.port = p
		}
	}

	conf.configuredIP = strings.TrimSpace(*ipFlag)
	if conf.configuredIP != "" {
		if ip4, ok := parseValidLocalIPv4(conf.configuredIP); ok {
			conf.configuredIP = ip4.String()
		} else {
			log.Printf("Warning: ignoring invalid or non-local IP override %q", conf.configuredIP)
			conf.configuredIP = ""
		}
	}

	conf.quizzes = quizzes

	return conf
}

func HTTPServer() {
	conf := parseServerConfig(os.Args[1:])

	frontendFS, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}

	fileServer := http.FileServerFS(frontendFS)

	quizzes := defaultQuizzes()

	fileQuizzes, err := loadQuizzes(conf.quizzes, nextQuizID(quizzes))
	if err != nil {
		log.Fatal(err)
	}
	quizzes = append(quizzes, fileQuizzes...)

	app := &App{
		Room:         NewRoom("1"),
		Sessions:     make(map[string]Session),
		adminCode:    randHex(adminCodeBytes),
		adminSession: randHex(sessionIDBytes),
		quizzes:      quizzes,
		port:         conf.port,
		configuredIP: conf.configuredIP,
		loginLimits:  make(map[string]*TokenBucket),
	}

	// A ticker for cleaning the login limit map
	clearLoginLimit := time.NewTicker(maxLoginTokens * loginInterval)
	defer clearLoginLimit.Stop()

	go func() {
		for range clearLoginLimit.C {
			app.ClearLoginLimits()
		}
	}()

	tmpl, err := template.ParseFS(webFS, "web/player.html")
	if err != nil {
		log.Fatal(err)
	}
	app.templates = tmpl

	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", app.handleIndex)
	mux.HandleFunc("POST /join", app.handleJoin)
	mux.HandleFunc("GET /play", app.handlePlay)

	mux.HandleFunc("GET /ws", app.handleWebSocket)

	mux.Handle("/css/", fileServer)
	mux.Handle("/js/", fileServer)
	mux.Handle("/audio/", fileServer)
	mux.Handle("GET /favicon.svg", fileServer)

	mux.HandleFunc("POST /admin/login", app.handleAdminLogin)
	mux.HandleFunc("GET /admin", app.handleAdmin)
	mux.HandleFunc("GET /admin/quizzes", app.handleQuizzes)
	mux.HandleFunc("GET /admin/network", app.handleAdminNetwork)
	mux.HandleFunc("GET /admin/qr", app.handleAdminQR)
	mux.HandleFunc("POST /admin/quizzes", app.handleAddQuiz)
	mux.HandleFunc("GET /admin/quizzes/new", app.handleQuizEditor)

	mux.HandleFunc("GET /admin/ws", app.handleAdminWebSocket)

	netInfo := app.NetworkInfo()
	log.Printf("Server is listening on %s", conf.addr)
	if netInfo.Selected != nil {
		log.Printf("Player join URL: %s (%s)", netInfo.Selected.URL, netInfo.Selected.Interface)
		log.Printf("Admin URL: %sadmin (%s)", netInfo.Selected.URL, netInfo.Selected.Interface)
	}
	log.Printf("Admin login code: %s", app.adminCode)
	log.Fatal(http.ListenAndServe(conf.addr, mux))
}
