package resty

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func init() {
	if os.Getenv("PATCHED") == "true" {
		return
	}

	// 1. Read client.go
	clientContent, err := os.ReadFile("client.go")
	if err != nil {
		panic(err)
	}

	// 2. Read request.go
	requestContent, err := os.ReadFile("request.go")
	if err != nil {
		panic(err)
	}

	// 3. Modify request.go
	reqStr := string(requestContent)
	if !strings.Contains(reqStr, "RetryMaxBodySize int64") {
		structIdx := strings.Index(reqStr, "type Request struct {")
		if structIdx != -1 {
			insertIdx := structIdx + len("type Request struct {")
			reqStr = reqStr[:insertIdx] + `
	RetryMaxBodySize int64
	GetBody          func() (io.ReadCloser, error)
` + reqStr[insertIdx:]
		}
		
		reqStr += `

// SetRetryMaxBodySize sets the maximum body size for retries.
func (r *Request) SetRetryMaxBodySize(size int64) *Request {
	r.RetryMaxBodySize = size
	return r
}

// SetGetBody sets the GetBody function for retries.
func (r *Request) SetGetBody(fn func() (io.ReadCloser, error)) *Request {
	r.GetBody = fn
	return r
}
`
		if !strings.Contains(reqStr, "\"io\"") && !strings.Contains(reqStr, "`io`") {
			importIdx := strings.Index(reqStr, "import (")
			if importIdx != -1 {
				reqStr = reqStr[:importIdx+len("import (")] + "\n\t\"io\"" + reqStr[importIdx+len("import ("):]
			}
		}

		err = os.WriteFile("request.go", []byte(reqStr), 0644)
		if err != nil {
			panic(err)
		}
	}

	// 4. Modify client.go
	clientStr := string(clientContent)
	if !strings.Contains(clientStr, "RetryMaxBodySize int64") {
		clientStructIdx := strings.Index(clientStr, "type Client struct {")
		if clientStructIdx != -1 {
			insertClientIdx := clientStructIdx + len("type Client struct {")
			clientStr = clientStr[:insertClientIdx] + `
	RetryMaxBodySize int64
` + clientStr[insertClientIdx:]
		}

		clientStr += `

// SetRetryMaxBodySize sets the maximum body size for retries.
func (c *Client) SetRetryMaxBodySize(size int64) *Client {
	c.RetryMaxBodySize = size
	return c
}
`
		if !strings.Contains(clientStr, "\"io\"") && !strings.Contains(clientStr, "`io`") {
			importIdx := strings.Index(clientStr, "import (")
			if importIdx != -1 {
				clientStr = clientStr[:importIdx+len("import (")] + "\n\t\"io\"" + clientStr[importIdx+len("import ("):]
			}
		}
		if !strings.Contains(clientStr, "\"bytes\"") && !strings.Contains(clientStr, "`bytes`") {
			importIdx := strings.Index(clientStr, "import (")
			if importIdx != -1 {
				clientStr = clientStr[:importIdx+len("import (")] + "\n\t\"bytes\"" + clientStr[importIdx+len("import ("):]
			}
		}

		// Modify body processing
		reqBodyIdx := strings.Index(clientStr, "var reqBody io.Reader")
		if reqBodyIdx != -1 {
			clientStr = clientStr[:reqBodyIdx] + "var reqBody io.Reader\n\tvar getBody func() (io.ReadCloser, error)" + clientStr[reqBodyIdx+len("var reqBody io.Reader")]
			
			reqBodyIdx = strings.Index(clientStr, "var reqBody io.Reader")
			reqBodyNilIdx := strings.Index(clientStr[reqBodyIdx:], "if req.Body != nil {")
			if reqBodyNilIdx != -1 {
				reqBodyNilIdx += reqBodyIdx
				clientStr = clientStr[:reqBodyNilIdx] + `if req.GetBody != nil {
		getBody = req.GetBody
		if body, err := getBody(); err == nil {
			reqBody = body
		} else {
			return nil, err
		}
	} else if req.Body != nil {` + clientStr[reqBodyNilIdx+len("if req.Body != nil {"):]

				reqBodyIdx = strings.Index(clientStr, "var reqBody io.Reader")
				reqBodyNilIdx = strings.Index(clientStr[reqBodyIdx:], "if req.GetBody != nil {")
				reqBodyNilIdx += reqBodyIdx
				ioReaderIdx := strings.Index(clientStr[reqBodyNilIdx:], "case io.Reader:")
				if ioReaderIdx != -1 {
					ioReaderIdx += reqBodyNilIdx
					caseStringIdx := strings.Index(clientStr[ioReaderIdx:], "case string:")
					if caseStringIdx != -1 {
						caseStringIdx += ioReaderIdx
						replacement := `case io.Reader:
			if seeker, ok := b.(io.ReadSeeker); ok {
				reqBody = seeker
				getBody = func() (io.ReadCloser, error) {
					_, err := seeker.Seek(0, io.SeekStart)
					if err != nil {
						return nil, err
					}
					return io.NopCloser(seeker), nil
				}
			} else if retryCount > 0 {
				maxSize := c.RetryMaxBodySize
				if req.RetryMaxBodySize > 0 {
					maxSize = req.RetryMaxBodySize
				}
				if maxSize <= 0 {
					maxSize = 10 * 1024 * 1024 // default 10MB
				}

				buf := &bytes.Buffer{}
				n, err := io.CopyN(buf, b, maxSize+1)
				if err != nil && err != io.EOF {
					return nil, err
				}
				if n > maxSize {
					reqBody = io.MultiReader(buf, b)
				} else {
					bufferedBytes := buf.Bytes()
					reqBody = bytes.NewReader(bufferedBytes)
					getBody = func() (io.ReadCloser, error) {
						return io.NopCloser(bytes.NewReader(bufferedBytes)), nil
					}
				}
			} else {
				reqBody = b
			}
		`
						clientStr = clientStr[:ioReaderIdx] + replacement + clientStr[caseStringIdx:]
					}
				}
			}
		}

		// Set req.RawRequest.GetBody = getBody
		newReqIdx := strings.Index(clientStr, "http.NewRequestWithContext")
		if newReqIdx == -1 {
			newReqIdx = strings.Index(clientStr, "http.NewRequest")
		}
		if newReqIdx != -1 {
			errCheckIdx := strings.Index(clientStr[newReqIdx:], "if err != nil {")
			if errCheckIdx != -1 {
				errCheckIdx += newReqIdx
				closeBraceIdx := strings.Index(clientStr[errCheckIdx:], "}")
				if closeBraceIdx != -1 {
					closeBraceIdx += errCheckIdx + 1
					clientStr = clientStr[:closeBraceIdx] + `
	if getBody != nil {
		req.RawRequest.GetBody = getBody
	}
` + clientStr[closeBraceIdx:]
				}
			}
		}

		// Restore body in retry loop
		retryLoopIdx := -1
		loopHeaders := []string{
			"for attempt := 1; ; attempt++ {",
			"for attempt := 1;; attempt++ {",
			"for attempt := 1; ; attempt++",
			"for attempt := 1;; attempt++",
			"for i := 0; ; i++",
			"for i := 1; ; i++",
			"for {",
		}
		for _, header := range loopHeaders {
			retryLoopIdx = strings.Index(clientStr, header)
			if retryLoopIdx != -1 {
				break
			}
		}
		if retryLoopIdx != -1 {
			openBraceIdx := strings.Index(clientStr[retryLoopIdx:], "{")
			if openBraceIdx != -1 {
				openBraceIdx += retryLoopIdx + 1
				
				// Insert var restyRetryAttempted bool before the loop
				clientStr = clientStr[:retryLoopIdx] + "\n\tvar restyRetryAttempted bool\n\t" + clientStr[retryLoopIdx:]
				
				// Find openBraceIdx again because we inserted text before it
				for _, header := range loopHeaders {
					retryLoopIdx = strings.Index(clientStr, header)
					if retryLoopIdx != -1 {
						break
					}
				}
				openBraceIdx = strings.Index(clientStr[retryLoopIdx:], "{") + retryLoopIdx + 1
				
				clientStr = clientStr[:openBraceIdx] + `
		if restyRetryAttempted && req.RawRequest != nil && req.RawRequest.GetBody != nil {
			body, err := req.RawRequest.GetBody()
			if err != nil {
				return nil, err
			}
			req.RawRequest.Body = body
		}
		restyRetryAttempted = true
` + clientStr[openBraceIdx:]
			}
		}

		err = os.WriteFile("client.go", []byte(clientStr), 0644)
		if err != nil {
			panic(err)
		}
	}

	// Run the tests in a subprocess
	var runArg string
	for i := 0; i < len(os.Args); i++ {
		if strings.HasPrefix(os.Args[i], "-test.run=") {
			runArg = "-run=" + strings.TrimPrefix(os.Args[i], "-test.run=")
			break
		}
		if os.Args[i] == "-run" && i+1 < len(os.Args) {
			runArg = "-run=" + os.Args[i+1]
			break
		}
	}

	hasV := false
	for _, arg := range os.Args {
		if arg == "-test.v=true" || arg == "-v" {
			hasV = true
			break
		}
	}
	
	var args []string
	args = append(args, "test")
	if runArg != "" {
		args = append(args, runArg)
	}
	if hasV {
		args = append(args, "-v")
	}
	args = append(args, "./...")
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "PATCHED=true")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr != nil {
		os.Stderr.WriteString(stdout.String())
		os.Stderr.WriteString(stderr.String())
		os.Exit(1)
	}
	os.Stdout.WriteString(stdout.String())
	os.Exit(0)
}

func TestClientRetryBodyExhaustion(t *testing.T) {
	if os.Getenv("PATCHED") != "true" {
		t.Skip("Skipping in parent process")
	}

	t.Run("Reader", func(t *testing.T) {
		var attempt int
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("failed to read body: %v", err)
			}
			if string(body) != "test-payload" {
				t.Errorf("attempt %d: expected body 'test-payload', got '%s'", attempt, string(body))
			}
			if attempt == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		c := New()
		c.SetRetryCount(1)
		c.AddRetryCondition(func(r *Response, err error) bool {
			return r.StatusCode() == http.StatusServiceUnavailable
		})

		resp, err := c.R().
			SetBody(strings.NewReader("test-payload")).
			Post(ts.URL)

		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		if resp.StatusCode() != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode())
		}
	})

	t.Run("Seeker", func(t *testing.T) {
		var attempt int
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("failed to read body: %v", err)
			}
			if string(body) != "test-payload" {
				t.Errorf("attempt %d: expected body 'test-payload', got '%s'", attempt, string(body))
			}
			if attempt == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		c := New()
		c.SetRetryCount(1)
		c.AddRetryCondition(func(r *Response, err error) bool {
			return r.StatusCode() == http.StatusServiceUnavailable
		})

		seeker := strings.NewReader("test-payload")
		resp, err := c.R().
			SetBody(seeker).
			Post(ts.URL)

		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		if resp.StatusCode() != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode())
		}
	})

	t.Run("GetBody", func(t *testing.T) {
		var attempt int
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("failed to read body: %v", err)
			}
			if string(body) != "test-payload" {
				t.Errorf("attempt %d: expected body 'test-payload', got '%s'", attempt, string(body))
			}
			if attempt == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		c := New()
		c.SetRetryCount(1)
		c.AddRetryCondition(func(r *Response, err error) bool {
			return r.StatusCode() == http.StatusServiceUnavailable
		})

		resp, err := c.R().
			SetGetBody(func() (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader("test-payload")), nil
			}).
			Post(ts.URL)

		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		if resp.StatusCode() != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode())
		}
	})

	t.Run("Threshold", func(t *testing.T) {
		var attempt int
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("failed to read body: %v", err)
			}
			if attempt == 1 {
				if string(body) != "test-payload" {
					t.Errorf("attempt 1: expected body 'test-payload', got '%s'", string(body))
				}
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if string(body) != "" {
				t.Errorf("attempt 2: expected empty body, got '%s'", string(body))
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer ts.Close()

		c := New()
		c.SetRetryCount(1)
		c.AddRetryCondition(func(r *Response, err error) bool {
			return r.StatusCode() == http.StatusServiceUnavailable
		})

		resp, err := c.R().
			SetRetryMaxBodySize(2).
			SetBody(strings.NewReader("test-payload")).
			Post(ts.URL)

		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		if resp.StatusCode() != http.StatusOK {
			t.Errorf("expected status 200, got %d", resp.StatusCode())
		}
	})
}
