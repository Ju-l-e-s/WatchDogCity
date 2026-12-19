package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/watchdog/dispatcher"
)

func loadAWSConfig(ctx context.Context) (aws.Config, error) {
	return config.LoadDefaultConfig(ctx)
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

var sharedDeps *notifierDeps

func init() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("init: load aws config: %v", err)
	}
	db := dynamodb.NewFromConfig(cfg)
	tables := [3]string{envOrDefault("COUNCILS_TABLE", "watchdog-councils"), envOrDefault("DELIBERATIONS_TABLE", "watchdog-deliberations"), envOrDefault("NEWSLETTER_RELEASES_TABLE", "watchdog-newsletter-releases")}
	sharedDeps = &notifierDeps{
		controls:           &dispatcher.Cloud{DB: db, S3: s3.NewFromConfig(cfg), SNS: sns.NewFromConfig(cfg), Bucket: os.Getenv("NEWSLETTER_LEDGER_BUCKET"), Topic: os.Getenv("NEWSLETTER_TOPIC"), Tables: tables},
		deliberationsTable: tables[1],
		autoEnabled:        os.Getenv("NEWSLETTER_AUTO_ENABLED") == "true" && os.Getenv("NEWSLETTER_ROLE") == "dispatcher",
		ddb:                db,
		httpClient: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				MaxIdleConns:        10,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		brevoKey:        os.Getenv("BREVO_API_KEY"),
		brevoTemplateID: envInt("BREVO_NEWSLETTER_TEMPLATE_ID", 2),
		brevoListID:     envInt("BREVO_LIST_ID", 0),
		testEmail:       envOrDefault("BREVO_TEST_EMAIL", os.Getenv("ADMIN_EMAIL")),
		releasesTable:   envOrDefault("NEWSLETTER_RELEASES_TABLE", "watchdog-newsletter-releases"),
		senderEmail:     envOrDefault("SENDER_EMAIL", "newsletter@lobservatoiredebegles.fr"),
		councilsTable:   envOrDefault("COUNCILS_TABLE", "watchdog-councils"),
		now:             time.Now,
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "release" {
		if err := sharedDeps.runReleaseCommand(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if os.Getenv("NEWSLETTER_ROLE") == "dispatcher" {
		lambda.Start(sharedDeps.tick)
		return
	}
	lambda.Start(HandleRequest)
}
