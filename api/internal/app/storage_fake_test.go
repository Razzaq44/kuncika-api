package app_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

const (
	testStorageKey    = "service-key-test"
	testStorageBucket = "car-photos"
	testPrivateBucket = "driver-documents"
)

type storedObject struct {
	path        string
	contentType string
	apiKey      string
	authorize   string
	upsert      string
	data        []byte
}

type fakeStorage struct {
	mutex      sync.Mutex
	objects    map[string]storedObject
	uploads    []storedObject
	deletes    []string
	failUpload int
	failDelete int
}

var fakeStore = &fakeStorage{objects: map[string]storedObject{}}

func (f *fakeStorage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	objectPath, bucket, authenticated, found := f.locate(r.URL.Path)
	if !found {
		http.NotFound(w, r)
		return
	}

	f.mutex.Lock()
	defer f.mutex.Unlock()
	switch r.Method {
	case http.MethodGet:
		object, exists := f.objects[objectPath]
		if !authenticated || bucket != testPrivateBucket || !exists || r.Header.Get("apikey") != testStorageKey {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", object.contentType)
		_, _ = w.Write(object.data)
	case http.MethodPost:
		data, _ := io.ReadAll(r.Body)
		object := storedObject{
			path: objectPath, contentType: r.Header.Get("Content-Type"), apiKey: r.Header.Get("apikey"),
			authorize: r.Header.Get("Authorization"), upsert: r.Header.Get("x-upsert"), data: data,
		}
		f.uploads = append(f.uploads, object)
		if f.failUpload != 0 {
			w.WriteHeader(f.failUpload)
			fmt.Fprint(w, `{"error":"failed"}`)
			return
		}
		f.objects[objectPath] = object
		fmt.Fprintf(w, `{"Key":"%s/%s"}`, bucket, objectPath)
	case http.MethodDelete:
		f.deletes = append(f.deletes, objectPath)
		if f.failDelete != 0 {
			w.WriteHeader(f.failDelete)
			fmt.Fprint(w, `{"error":"failed"}`)
			return
		}
		delete(f.objects, objectPath)
		fmt.Fprint(w, `{"message":"Successfully deleted"}`)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeStorage) locate(path string) (objectPath, bucket string, authenticated, found bool) {
	rest, ok := strings.CutPrefix(path, "/storage/v1/object/")
	if !ok {
		return "", "", false, false
	}
	if after, isAuthenticated := strings.CutPrefix(rest, "authenticated/"); isAuthenticated {
		rest, authenticated = after, true
	}
	for _, name := range []string{testStorageBucket, testPrivateBucket} {
		if objectPath, ok := strings.CutPrefix(rest, name+"/"); ok {
			return objectPath, name, authenticated, true
		}
	}
	return "", "", false, false
}

func (f *fakeStorage) reset() {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.objects, f.uploads, f.deletes = map[string]storedObject{}, nil, nil
	f.failUpload, f.failDelete = 0, 0
}

func (f *fakeStorage) uploadCount() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return len(f.uploads)
}

func (f *fakeStorage) lastUpload() storedObject {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.uploads[len(f.uploads)-1]
}

func (f *fakeStorage) deleted() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return append([]string(nil), f.deletes...)
}

func (f *fakeStorage) objectCount() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return len(f.objects)
}

func (f *fakeStorage) failUploads(status int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.failUpload = status
}

func (f *fakeStorage) failDeletes(status int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.failDelete = status
}
