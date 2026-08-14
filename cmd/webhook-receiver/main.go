package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/blockpay", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid JSON"})
			return
		}

		log.Printf("received webhook event=%v delivery=%s", payload["event_type"], r.Header.Get("X-BlockPay-Delivery-ID"))
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "received_at": time.Now().UTC()})
	})

	log.Println("webhook receiver listening on :9000")
	if err := http.ListenAndServe(":9000", mux); err != nil {
		log.Fatalf("webhook receiver failed: %v", err)
	}
}
