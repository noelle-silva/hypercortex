package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gorilla/websocket"
)

type service struct {
	dataDir          string
	stateDir         string
	reposDir         string
	repoTrashDir     string
	legacyLibraryDir string
	mu               sync.Mutex
	uploadTasks      *assetUploadTaskStore
	accessServer     *accessServer
	changes          *changeHub
	// 插件声明指纹调和：每个仓库进程内只执行一次，保证派生索引与插件声明一致。
	pluginMu         sync.Mutex
	pluginReadyRepos map[string]bool
}

func main() {
	if err := run(); err != nil {
		log.Printf("fatal %v", err)
		os.Exit(1)
	}
}

func run() error {
	token := strings.TrimSpace(os.Getenv("FW_APP_SESSION_TOKEN"))
	if token == "" {
		return errors.New("hypercortex-backend missing FW_APP_SESSION_TOKEN")
	}

	svc, err := newService()
	if err != nil {
		return err
	}
	if err := svc.ensureRoots(); err != nil {
		return err
	}
	if err := svc.startExternalAccessServer(); err != nil {
		log.Printf("外部访问服务未启动：%v", err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("failed to bind local websocket: %w", err)
	}

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go handleConnection(conn, svc)
	})}

	addr := listener.Addr().(*net.TCPAddr)
	writeReady(addr.Port)
	log.Printf("ready {\"url\":\"ws://127.0.0.1:%d\"}", addr.Port)

	return server.Serve(listener)
}

func newService() (*service, error) {
	dataDir := strings.TrimSpace(os.Getenv("FW_APP_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(mustGetwd(), "data")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("解析数据目录失败: %w", err)
	}

	stateDir := filepath.Join(dataDir, stateDirName)
	reposDir := filepath.Join(dataDir, reposDirName)
	repoTrashDir := filepath.Join(dataDir, repoTrashDirName)
	legacyLibraryDir := filepath.Join(dataDir, legacyLibraryName)
	stateDir, err = filepath.Abs(stateDir)
	if err != nil {
		return nil, fmt.Errorf("解析状态目录失败: %w", err)
	}
	reposDir, err = filepath.Abs(reposDir)
	if err != nil {
		return nil, fmt.Errorf("解析仓库池目录失败: %w", err)
	}
	repoTrashDir, err = filepath.Abs(repoTrashDir)
	if err != nil {
		return nil, fmt.Errorf("解析仓库回收站目录失败: %w", err)
	}
	legacyLibraryDir, err = filepath.Abs(legacyLibraryDir)
	if err != nil {
		return nil, fmt.Errorf("解析历史知识库目录失败: %w", err)
	}

	svc := &service{
		dataDir:          dataDir,
		stateDir:         stateDir,
		reposDir:         reposDir,
		repoTrashDir:     repoTrashDir,
		legacyLibraryDir: legacyLibraryDir,
		uploadTasks:      newAssetUploadTaskStore(),
		pluginReadyRepos: map[string]bool{},
	}
	svc.accessServer = newAccessServer(svc)
	svc.changes = newChangeHub()
	return svc, nil
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

func handleConnection(conn *websocket.Conn, svc *service) {
	client := &changeClient{conn: conn}
	svc.changes.register(client)
	defer func() {
		svc.changes.unregister(client)
		_ = conn.Close()
	}()
	for {
		var frame requestFrame
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		if frame.ID == "" || frame.Type != "request" {
			continue
		}

		result, err := svc.dispatchSafe(frame.Method, frame.Params)
		response := responseFrame{ID: frame.ID, Type: "response", OK: err == nil, Result: result}
		if err != nil {
			payload := map[string]any{"message": convergeErrorMessage(frame.Method, err)}
			// 机器可读错误码随响应透出：前端据此区分版本冲突等需要特殊处理的失败。
			if code := convergeErrorCode(frame.Method, err); code != "" {
				payload["code"] = code
			}
			response.Error = payload
		}
		_ = client.writeJSON(response)
	}
}

func (svc *service) dispatchSafe(method string, params json.RawMessage) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("请求处理异常：%v", recovered)
		}
	}()
	return svc.dispatch(method, params)
}

func writeReady(port int) {
	ready := map[string]any{
		"type": "ready",
		"ipc": map[string]any{
			"mode":            "direct",
			"transport":       "local-websocket",
			"url":             fmt.Sprintf("ws://127.0.0.1:%d", port),
			"protocolVersion": 1,
		},
	}
	line, _ := json.Marshal(ready)
	fmt.Println(string(line))
}

func (svc *service) ensureRoots() error {
	for _, dir := range []string{svc.dataDir, svc.stateDir, svc.reposDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := svc.runDataMigrations(); err != nil {
		return err
	}
	return svc.ensureRepoPool()
}
