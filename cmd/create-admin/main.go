package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"verity-qa/internal/db"
	"verity-qa/internal/seed"
	"verity-qa/internal/users"
)

func main() {
	emailFlag := flag.String("email", "", "Administrator email address")
	nameFlag := flag.String("name", "", "Administrator full name")
	passwordFlag := flag.String("password", "", "Administrator password (min 8 chars)")
	flag.Parse()

	if err := db.LoadDotEnv(".env"); err != nil {
		log.Fatalf("failed to load .env: %v", err)
	}

	cfg, err := db.LoadConfigFromEnv()
	if err != nil {
		log.Fatalf("invalid database configuration: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, cfg)
	if err != nil {
		log.Fatalf("failed to connect to PostgreSQL: %v", err)
	}
	defer pool.Close()

	reader := bufio.NewReader(os.Stdin)

	email := strings.TrimSpace(*emailFlag)
	if email == "" {
		fmt.Print("Admin email: ")
		line, _ := reader.ReadString('\n')
		email = strings.TrimSpace(line)
	}

	name := strings.TrimSpace(*nameFlag)
	if name == "" {
		fmt.Print("Admin full name: ")
		line, _ := reader.ReadString('\n')
		name = strings.TrimSpace(line)
	}

	password := *passwordFlag
	if password == "" {
		fmt.Print("Admin password (min 8 chars): ")
		if term.IsTerminal(int(os.Stdin.Fd())) {
			raw, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				log.Fatalf("failed to read password: %v", err)
			}
			password = string(raw)
		} else {
			line, _ := reader.ReadString('\n')
			password = strings.TrimRight(line, "\r\n")
		}
	}

	if email == "" || !strings.Contains(email, "@") {
		log.Fatal("a valid email address is required")
	}
	if name == "" {
		log.Fatal("full name is required")
	}
	if len(password) < 8 {
		log.Fatal("password must be at least 8 characters")
	}

	userStore := users.NewStore(pool)
	created, err := userStore.Create(ctx, users.CreateInput{
		Email:      email,
		FullName:   name,
		Role:       "admin",
		AvatarTone: "indigo",
		Password:   password,
	}, 0)
	if err != nil {
		log.Fatalf("failed to create administrator: %v", err)
	}

	fmt.Printf("Created administrator: id=%d email=%s role=%s\n", created.ID, created.Email, created.Role)
	if err := seed.EnsureStarterWorkspace(ctx, pool); err != nil {
		log.Printf("warning: seeding starter workspace: %v", err)
	}
}
