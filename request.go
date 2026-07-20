package resty

import (
	"bytes"
	"io"
	"net/http"
)

type Request struct {
	httpRequest *http.Request
	body        io.Reader
	getBody     func() (io.ReadCloser, error)
	bufferedBody []byte
}

func (r *Request) SetBody(body io.Reader) {
	r.body = body
	if rs, ok := body.(io.ReadSeeker); ok {
	r.httpRequest.Body = rs
	} else {
		// Buffer the body if it's not a ReadSeeker
		buf, err := io.ReadAll(body)
		if err!= nil {
			// Handle error appropriately
			panic(err)
		}
		r.bufferedBody = buf
		r.httpRequest.Body = bytes.NewReader(buf)
	}
}

func (r *Request) GetBody() (io.ReadCloser, error) {
	if r.getBody!= nil {
		return r.getBody()
	}
	if len(r.bufferedBody) > 0 {
		return io.NopCloser(bytes.NewReader(r.bufferedBody)), nil
	}
	if rs, ok := r.body.(io.ReadSeeker); ok {
		_, err := rs.Seek(0, io.SeekStart)
		if err!= nil {
			return nil, err
		}
		return io.NopCloser(rs), nil
	}
	return nil, errors.New("body cannot be re-read")
}

func (r *Request) SetGetBody(getBody func() (io.ReadCloser, error)) {
	r.getBody = getBody
}
