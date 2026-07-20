package resty

import (
	"io"
	"net/http"
	"time"
)

type Client struct {
	retryCount int
	retryWait time.Duration
}

func (c *Client) Send(req *Request) (*http.Response, error) {
	var resp *http.Response
	var err error
	
	for i := 0; i <= c.retryCount; i++ {
		if i > 0 {
			time.Sleep(c.retryWait)
		}
		
		// Reset the request body before each retry
		body, err := req.GetBody()
		if err!= nil {
			return nil, err
		}
		req.httpRequest.Body = body
		
		resp, err = http.DefaultClient.Do(req.httpRequest)
		if err == nil && (resp.StatusCode < 500 || resp.StatusCode >= 600) {
			break
		}
	}
	
	return resp, err
}
