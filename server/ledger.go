package server

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	gamev1alpha1 "github.com/unmango/game/gen/dev/unmango/game/v1alpha1"
	"github.com/unmango/game/gen/dev/unmango/game/v1alpha1/gamev1alpha1connect"

	"github.com/unmango/game/convert"
	"github.com/unmango/game/ledger"
)

// Ledger serves LedgerService over one ledger file.
type Ledger struct {
	Log *ledger.Ledger
}

var _ gamev1alpha1connect.LedgerServiceHandler = Ledger{}

// Append implements LedgerService.
func (s Ledger) Append(_ context.Context, req *connect.Request[gamev1alpha1.AppendRequest]) (*connect.Response[gamev1alpha1.AppendResponse], error) {
	ev := req.Msg.GetEvent()
	if err := ev.GetTimestamp().CheckValid(); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	err := s.Log.Append(ledger.Event{
		Path:  ev.GetPath(),
		Time:  ev.GetTimestamp().AsTime(),
		Delta: convert.NumberFromProto(ev.GetDelta()),
	})
	if errors.Is(err, ledger.ErrInvalid) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&gamev1alpha1.AppendResponse{}), nil
}

// Fold implements LedgerService.
func (s Ledger) Fold(_ context.Context, req *connect.Request[gamev1alpha1.FoldRequest]) (*connect.Response[gamev1alpha1.FoldResponse], error) {
	return connect.NewResponse(&gamev1alpha1.FoldResponse{
		Value: convert.NumberToProto(s.Log.Fold(req.Msg.GetPath())),
	}), nil
}

// Stream implements LedgerService.
func (s Ledger) Stream(ctx context.Context, req *connect.Request[gamev1alpha1.StreamRequest], stream *connect.ServerStream[gamev1alpha1.StreamResponse]) error {
	path := req.Msg.GetPath()
	for e, err := range s.Log.Events() {
		if err != nil {
			return connect.NewError(connect.CodeInternal, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path != "" && path != e.Path {
			continue
		}
		err := stream.Send(&gamev1alpha1.StreamResponse{Event: &gamev1alpha1.Event{
			Path:      e.Path,
			Timestamp: timestamppb.New(e.Time),
			Delta:     convert.NumberToProto(e.Delta),
		}})
		if err != nil {
			return err
		}
	}
	return nil
}
