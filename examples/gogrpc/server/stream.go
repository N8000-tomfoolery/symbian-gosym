package main

import (
	"context"
	"hash/crc32"
	"io"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "gogrpc/streampb"
)

// streamServer implements the Stream service (streampb/stream.proto).
type streamServer struct {
	pb.UnimplementedStreamServer
}

func (streamServer) Echo(_ context.Context, c *pb.Chunk) (*pb.Chunk, error) {
	if c.GetFailCode() != 0 {
		return nil, status.Error(codes.Code(c.GetFailCode()), c.GetFailMessage())
	}
	return c, nil
}

func (streamServer) Download(r *pb.DownloadRequest, s pb.Stream_DownloadServer) error {
	for i := 0; i < int(r.GetCount()); i++ {
		if i > 0 && r.GetIntervalMs() > 0 {
			select {
			case <-time.After(time.Duration(r.GetIntervalMs()) * time.Millisecond):
			case <-s.Context().Done():
				return status.FromContextError(s.Context().Err()).Err()
			}
		}
		if err := s.Send(pb.NewChunk(i, int(r.GetSize()))); err != nil {
			return err
		}
	}
	return nil
}

func (streamServer) Upload(s pb.Stream_UploadServer) error {
	sum := &pb.UploadSummary{}
	h := crc32.NewIEEE()
	for {
		c, err := s.Recv()
		if err == io.EOF {
			sum.Crc32 = h.Sum32()
			return s.SendAndClose(sum)
		}
		if err != nil {
			return err
		}
		sum.Count++
		sum.Bytes += int64(len(c.GetData()))
		h.Write(c.GetData())
		if !c.Valid() {
			sum.Bad++
		}
	}
}

func (streamServer) Chat(s pb.Stream_ChatServer) error {
	for {
		c, err := s.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.Send(c); err != nil {
			return err
		}
	}
}
