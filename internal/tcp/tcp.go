package tcp

import (
	"context"
	"encoding/binary"
	"io"
	"log"
	"net"

	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/ingest"
)

// Server accepts raw binary frames over TCP and delegates each to the ingest
// service. It reads a fixed 47-byte frame per connection.
type Server struct {
	addr   string
	ingest *ingest.Service
}

func NewServer(addr string, ing *ingest.Service) *Server {
	return &Server{addr: addr, ingest: ing}
}

func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	log.Printf("tcp listening on %s", s.addr)

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
				log.Printf("tcp accept: %v", err)
				continue
			}
		}
		go s.handle(conn)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	buf := make([]byte, frame.TotalFrameLen)
	if _, err := io.ReadFull(conn, buf); err != nil {
		// too short to be meaningful
		_, _ = s.ingest.Process(context.Background(), buf)
		return
	}
	res, err := s.ingest.Process(context.Background(), buf)
	if err != nil {
		_ = err
		return
	}
	// acknowledge with a small response: status byte + 4-byte hit count
	resp := make([]byte, 5)
	if res.Dedup {
		resp[0] = 'D'
	} else {
		resp[0] = 'S'
	}
	binary.BigEndian.PutUint32(resp[1:], uint32(res.HitCount))
	_, _ = conn.Write(resp)
}
