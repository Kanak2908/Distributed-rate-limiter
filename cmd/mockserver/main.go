// mockserver runs lightweight HTTP servers that simulate backend microservices.
// A single binary handles all three services (users, orders, products) by
// inspecting the PORT environment variable.
//
// Each endpoint returns realistic JSON payloads and simulates variable latency
// so the gateway's proxy and rate-limiter behaviour can be tested end-to-end.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"time"
)

func main() {
	port := envOr("PORT", "8081")
	service := envOr("SERVICE_NAME", "users")

	mux := http.NewServeMux()

	switch service {
	case "users":
		registerUsersRoutes(mux)
	case "orders":
		registerOrdersRoutes(mux)
	case "products":
		registerProductsRoutes(mux)
	default:
		fmt.Fprintf(os.Stderr, "unknown SERVICE_NAME: %s\n", service)
		os.Exit(1)
	}

	// Health check common to all services
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": service})
	})

	addr := ":" + port
	fmt.Printf("[%s] mock backend listening on %s\n", service, addr)
	if err := http.ListenAndServe(addr, loggingHandler(service, mux)); err != nil {
		fmt.Fprintf(os.Stderr, "[%s] server error: %v\n", service, err)
		os.Exit(1)
	}
}

// ── Users Service ────────────────────────────────────────────────────────────

func registerUsersRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/users", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(10, 50)
		users := []map[string]interface{}{
			{"id": "u_001", "name": "Alice Sharma", "email": "alice@example.com", "role": "admin"},
			{"id": "u_002", "name": "Bob Patel", "email": "bob@example.com", "role": "member"},
			{"id": "u_003", "name": "Carol Wu", "email": "carol@example.com", "role": "member"},
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"users": users,
			"total": len(users),
		})
	})

	mux.HandleFunc("/users/", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(5, 30)
		userID := r.URL.Path[len("/users/"):]
		if userID == "" {
			writeJSON(w, http.StatusBadRequest, errBody("user id required"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"id":    userID,
			"name":  "Demo User",
			"email": "demo@example.com",
			"role":  "member",
			"created_at": time.Now().Add(-720 * time.Hour).Format(time.RFC3339),
		})
	})
}

// ── Orders Service ────────────────────────────────────────────────────────────

func registerOrdersRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/orders", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(20, 80) // orders service is slightly slower
		orders := []map[string]interface{}{
			{"id": "ord_001", "user_id": "u_001", "total": 149.99, "status": "delivered"},
			{"id": "ord_002", "user_id": "u_002", "total": 59.50, "status": "pending"},
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"orders": orders,
			"total":  len(orders),
		})
	})

	mux.HandleFunc("/orders/", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(10, 40)
		orderID := r.URL.Path[len("/orders/"):]
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"id":         orderID,
			"user_id":    "u_001",
			"total":      99.99,
			"status":     "shipped",
			"created_at": time.Now().Add(-24 * time.Hour).Format(time.RFC3339),
		})
	})
}

// ── Products Service ──────────────────────────────────────────────────────────

func registerProductsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/products", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(5, 25)
		products := []map[string]interface{}{
			{"id": "p_001", "name": "Mechanical Keyboard", "price": 129.99, "stock": 42},
			{"id": "p_002", "name": "USB-C Hub", "price": 49.99, "stock": 120},
			{"id": "p_003", "name": "Monitor Stand", "price": 79.99, "stock": 15},
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"products": products,
			"total":    len(products),
		})
	})

	mux.HandleFunc("/products/", func(w http.ResponseWriter, r *http.Request) {
		simulateLatency(5, 20)
		productID := r.URL.Path[len("/products/"):]
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"id":    productID,
			"name":  "Demo Product",
			"price": 99.99,
			"stock": rand.Intn(100),
		})
	})
}

// ── Helpers ────────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func errBody(msg string) map[string]string {
	return map[string]string{"error": msg}
}

// simulateLatency adds random latency in the [minMs, maxMs] range.
func simulateLatency(minMs, maxMs int) {
	d := minMs + rand.Intn(maxMs-minMs+1)
	time.Sleep(time.Duration(d) * time.Millisecond)
}

// loggingHandler wraps a handler to print simple access logs to stdout.
func loggingHandler(service string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		fmt.Printf("[%s] %s %s %s\n", service, r.Method, r.URL.Path, time.Since(start))
	})
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
