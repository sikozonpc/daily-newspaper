package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// bucket is the Laravel Cloud bucket: Kindle exports under sources/kindle/ and
// finished papers under papers/.
type bucket struct {
	client *s3.Client
	name   string
}

func openBucket(ctx context.Context) (*bucket, error) {
	name := os.Getenv("AWS_BUCKET")
	endpoint := os.Getenv("AWS_ENDPOINT_URL")
	if name == "" || endpoint == "" {
		return nil, errors.New("AWS_BUCKET and AWS_ENDPOINT_URL must be set")
	}
	// R2 has no AWS regions; "auto" is what it expects when none is given.
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = "auto"
	}

	// The keys come from AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY. R2 rejects
	// the checksums newer SDKs add to every request, so only send them when
	// an operation requires one.
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithRequestChecksumCalculation(aws.RequestChecksumCalculationWhenRequired),
		config.WithResponseChecksumValidation(aws.ResponseChecksumValidationWhenRequired),
	)
	if err != nil {
		return nil, fmt.Errorf("load bucket config: %w", err)
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
	return &bucket{client: client, name: name}, nil
}

func (b *bucket) put(ctx context.Context, key, contentType string, body []byte) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(b.name),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("upload %s: %w", key, err)
	}
	return nil
}

func (b *bucket) get(ctx context.Context, key string) ([]byte, error) {
	out, err := b.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.name),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", key, err)
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}

// list returns every key under prefix, following pages past the first 1000.
func (b *bucket) list(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	pages := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(b.name),
		Prefix: aws.String(prefix),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", prefix, err)
		}
		for _, obj := range page.Contents {
			keys = append(keys, aws.ToString(obj.Key))
		}
	}
	return keys, nil
}
