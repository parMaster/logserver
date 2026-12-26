package api

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/go-pkgz/routegroup"
	"github.com/parMaster/logserver/app/config"
	"github.com/parMaster/logserver/app/metrics"
	"github.com/parMaster/logserver/app/store"
	"github.com/parMaster/logserver/app/web"
)

// As soon as we need another API (GRPC, GraphQL, etc), we can:
// 1. Create an interface for it
// 2. Create a factory function that returns an instance of the interface
// 3. Replace all references to ApiServer with the interface
// 4. Replace the factory function with a switch statement that returns the appropriate instance
// 5. Replace the NewApiServer call with a call to the factory function

type ApiServer struct {
	ctx    context.Context
	config config.Config
	store  store.Storer
	cave   *metrics.Cave
}

func NewApiServer(ctx context.Context, config config.Config, cave *metrics.Cave) *ApiServer {
	l := &ApiServer{
		ctx:    ctx,
		config: config,
		cave:   cave,
	}

	// Initialize database
	err := store.Load(ctx, config, &l.store)
	if err != nil {
		log.Fatalf("Can't configure database %e", err)
	}

	return l
}

func (l *ApiServer) Start() error {
	httpServer := &http.Server{
		Addr:              l.config.Server.BindAddr,
		Handler:           l.router(),
		ReadHeaderTimeout: time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Second,
	}

	log.Printf("[INFO] Starting http server on %s", l.config.Server.BindAddr)

	go func() {
		<-l.ctx.Done()
		log.Printf("[INFO] Terminating http server")

		if err := httpServer.Close(); err != nil {
			log.Printf("[ERROR] failed to close http server, %v", err)
		}
	}()

	httpServer.ListenAndServe()

	return nil
}

func (l *ApiServer) router() http.Handler {

	mux := http.NewServeMux()
	router := routegroup.New(mux)

	router.HandleFunc("GET /api/v1/check", l.HandleCheck)
	router.Handle("GET /metrics", l.cave)

	router.HandleFunc("GET /web/chart_tpl.min.js", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(web.Chart_tpl_min_js))
	})

	router.HandleFunc("GET /view", func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(web.View_html))
	})

	router.HandleFunc("GET /viewData/{module}", func(rw http.ResponseWriter, r *http.Request) {
		if l.store == nil {
			rw.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		module := r.PathValue("module")
		if module == "" {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.Header().Set("Access-Control-Allow-Origin", "*")
		out, err := l.store.View(module)
		if err != nil {
			log.Printf("[ERROR] Failed to get view: %v", err)
			rw.WriteHeader(http.StatusInternalServerError)
			return
		}
		json.NewEncoder(rw).Encode(out)
	})

	return router
}

func (l *ApiServer) HandleCheck(w http.ResponseWriter, r *http.Request) {
	log.Printf("GET /api/v1/check")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
		log.Printf("[ERROR] %s", err.Error())
	}
}
