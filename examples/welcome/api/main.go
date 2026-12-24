package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"time"
)

func main() {
	inbox := net.JoinHostPort(os.Getenv("SMTP_HOST"), os.Getenv("SMTP_PORT"))
	http.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "POST /welcome to send a test email.")
	})
	http.HandleFunc("POST /welcome", func(w http.ResponseWriter, r *http.Request) {
		message := []byte("From: hello@example.test\r\nTo: walker@example.test\r\nSubject: Welcome to Bothy\r\n\r\nCome in out of the rain.\r\n")
		if err := smtp.SendMail(inbox, nil, "hello@example.test", []string{"walker@example.test"}, message); err != nil {
			log.Printf("send failed: %v", err)
			http.Error(w, "Could not send mail", http.StatusBadGateway)
			return
		}
		log.Print("Sent welcome email")
		fmt.Fprintln(w, "Sent welcome email")
	})
	server := http.Server{Addr: ":8080", ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
