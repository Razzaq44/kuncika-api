package fleet

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const storageRequestTimeout = 20 * time.Second

type Storage interface {
	Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error)
	Delete(ctx context.Context, objectPath string) error
	ObjectPath(publicURL string) (string, bool)
}

type SupabaseStorage struct {
	baseURL    string
	serviceKey string
	bucket     string
	httpClient *http.Client
}

func NewSupabaseStorage(baseURL, serviceKey, bucket string) *SupabaseStorage {
	return &SupabaseStorage{
		baseURL:    strings.TrimRight(baseURL, "/"),
		serviceKey: serviceKey,
		bucket:     bucket,
		httpClient: &http.Client{Timeout: storageRequestTimeout},
	}
}

func (s *SupabaseStorage) Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.objectURL(objectPath), bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("x-upsert", "false")
	s.authorize(request)

	response, err := s.httpClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return "", fmt.Errorf("supabase storage upload returned %d: %s", response.StatusCode, body)
	}
	return s.publicPrefix() + objectPath, nil
}

func (s *SupabaseStorage) Delete(ctx context.Context, objectPath string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.objectURL(objectPath), nil)
	if err != nil {
		return err
	}
	s.authorize(request)

	response, err := s.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return fmt.Errorf("supabase storage delete returned %d: %s", response.StatusCode, body)
	}
	return nil
}

func (s *SupabaseStorage) ObjectPath(publicURL string) (string, bool) {
	return strings.CutPrefix(publicURL, s.publicPrefix())
}

func (s *SupabaseStorage) authorize(request *http.Request) {
	request.Header.Set("apikey", s.serviceKey)
	request.Header.Set("Authorization", "Bearer "+s.serviceKey)
}

func (s *SupabaseStorage) objectURL(objectPath string) string {
	return s.baseURL + "/storage/v1/object/" + url.PathEscape(s.bucket) + "/" + escapePath(objectPath)
}

func (s *SupabaseStorage) publicPrefix() string {
	return s.baseURL + "/storage/v1/object/public/" + url.PathEscape(s.bucket) + "/"
}

func escapePath(objectPath string) string {
	segments := strings.Split(objectPath, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

func (s *SupabaseStorage) Download(ctx context.Context, objectPath string) ([]byte, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/storage/v1/object/authenticated/"+url.PathEscape(s.bucket)+"/"+escapePath(objectPath), nil)
	if err != nil {
		return nil, "", err
	}
	s.authorize(request)

	response, err := s.httpClient.Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return nil, "", fmt.Errorf("supabase storage download returned %d: %s", response.StatusCode, body)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxPhotoBytes+1))
	return data, response.Header.Get("Content-Type"), err
}
