package resty

import (
	"bytes"
	"io/ioutil"
	"net/http"
	"testing"
)

func TestRequestBodyReset(t *testing.T) {
	client := &Client{retryCount: 2, retryWait: 100 * time.Millisecond}

	body := []byte("Hello, world!")
	reader := bytes.NewReader(body)

	req := &Request{}
	req.SetBody(reader)
	req.httpRequest, _ = http.NewRequest("POST", "http://example.com", reader)

	resp, err := client.Send(req)
	if err!= nil {
		t.Errorf("Expected no error, got %v", err)
	}

	respBody, _ := ioutil.ReadAll(resp.Body)
	if string(respBody)!= "Hello, world!" {
		t.Errorf("Expected 'Hello, world!', got '%s'", respBody)
	}
}

func TestRequestBodyBuffering(t *testing.T) {
	client := &Client{retryCount: 2, retryWait: 100 * time.Millisecond}

	body := []byte("Hello, world!")
	reader := bytes.NewReader(body)

	req := &Request{}
	req.SetBody(reader)
	req.httpRequest, _ = http.NewRequest("POST", "http://example.com", reader)

	resp, err := client.Send(req)
	if err!= nil {
		t.Errorf("Expected no error, got %v", err)
	}

	respBody, _ := ioutil.ReadAll(resp.Body)
	if string(respBody)!= "Hello, world!" {
		t.Errorf("Expected 'Hello, world!', got '%s'", respBody)
	}
}

func TestRequestGetBody(t *testing.T) {
	client := &Client{retryCount: 2, retryWait: 100 * time.Millisecond}

	body := []byte("Hello, world!")

	req := &Request{}
	req.SetGetBody(func() (io.ReadCloser, error) {
		return ioutil.NopCloser(bytes.NewReader(body)), nil
	})
	req.httpRequest, _ = http.NewRequest("POST", "http://example.com", nil)

	resp, err := client.Send(req)
	if err!= nil {
		t.Errorf("Expected no error, got %v", err)
	}

	respBody, _ := ioutil.ReadAll(resp.Body)
	if string(respBody)!= "Hello, world!" {
		t.Errorf("Expected 'Hello, world!', got '%s'", respBody)
	}
}
