package server_test

import (
	"context"
	"math"
	"net/http/httptest"
	"time"

	"connectrpc.com/connect"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	gamev1alpha1 "github.com/unmango/game/gen/dev/unmango/game/v1alpha1"
	"github.com/unmango/game/gen/dev/unmango/game/v1alpha1/gamev1alpha1connect"

	"github.com/unmango/game/convert"
	"github.com/unmango/game/identity"
	"github.com/unmango/game/ledger"
	"github.com/unmango/game/seed"
	"github.com/unmango/game/server"
)

var _ = Describe("Handler", func() {
	var (
		id         identity.Identity
		ts         *httptest.Server
		calc       gamev1alpha1connect.CalculatorServiceClient
		ident      gamev1alpha1connect.IdentityServiceClient
		progress   gamev1alpha1connect.LedgerServiceClient
		ctx        = context.Background()
		expCurve   = &gamev1alpha1.Curve{Family: &gamev1alpha1.Curve_Exponential{Exponential: &gamev1alpha1.Exponential{Base: &gamev1alpha1.Number{Mantissa: 1, Exponent: 1}, Growth: 1.15}}}
		emptyCurve = &gamev1alpha1.Curve{}
	)

	BeforeEach(func() {
		var err error
		id, err = identity.Generate(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
		Expect(err).NotTo(HaveOccurred())
		log, err := ledger.Open(GinkgoT().TempDir())
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(log.Close)
		ts = httptest.NewServer(server.Handler(id, log))
		DeferCleanup(ts.Close)
		calc = gamev1alpha1connect.NewCalculatorServiceClient(ts.Client(), ts.URL)
		ident = gamev1alpha1connect.NewIdentityServiceClient(ts.Client(), ts.URL)
		progress = gamev1alpha1connect.NewLedgerServiceClient(ts.Client(), ts.URL)
	})

	It("derives a sub-seed from the identity's root", func() {
		res, err := calc.Derive(ctx, connect.NewRequest(&gamev1alpha1.DeriveRequest{Path: "character/strength"}))
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Msg.GetSeed()).To(Equal(seed.Derive(id.Seed, "character/strength")))
	})

	It("evaluates a curve", func() {
		res, err := calc.Evaluate(ctx, connect.NewRequest(&gamev1alpha1.EvaluateRequest{Curve: expCurve, N: 10}))
		Expect(err).NotTo(HaveOccurred())
		got := convert.NumberFromProto(res.Msg.GetValue()).Float64()
		Expect(got).To(BeNumerically("~", 10*math.Pow(1.15, 10), 1e-9))
	})

	It("sums a curve", func() {
		res, err := calc.Cumulative(ctx, connect.NewRequest(&gamev1alpha1.CumulativeRequest{Curve: expCurve, From: 0, To: 3}))
		Expect(err).NotTo(HaveOccurred())
		Expect(convert.NumberFromProto(res.Msg.GetValue()).Float64()).To(BeNumerically("~", 34.725, 1e-9))
	})

	It("inverts a curve", func() {
		res, err := calc.Invert(ctx, connect.NewRequest(&gamev1alpha1.InvertRequest{Curve: expCurve, From: 0, Budget: &gamev1alpha1.Number{Mantissa: 4, Exponent: 1}}))
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Msg.GetCount()).To(Equal(int64(3)))
	})

	It("advances a rate over a duration", func() {
		rate := &gamev1alpha1.Curve{Family: &gamev1alpha1.Curve_Linear{Linear: &gamev1alpha1.Linear{Intercept: &gamev1alpha1.Number{Mantissa: 2}}}}
		res, err := calc.Advance(ctx, connect.NewRequest(&gamev1alpha1.AdvanceRequest{Rate: rate, Level: 0, Elapsed: durationpb.New(90 * time.Second)}))
		Expect(err).NotTo(HaveOccurred())
		Expect(convert.NumberFromProto(res.Msg.GetValue()).Float64()).To(BeNumerically("~", 180, 1e-9))
	})

	It("rejects a curve with no family", func() {
		_, err := calc.Evaluate(ctx, connect.NewRequest(&gamev1alpha1.EvaluateRequest{Curve: emptyCurve}))
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeInvalidArgument))
	})

	It("reports the identity", func() {
		res, err := ident.GetIdentity(ctx, connect.NewRequest(&gamev1alpha1.GetIdentityRequest{}))
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Msg.GetPublicKey()).To(Equal([]byte(id.PublicKey())))
		Expect(res.Msg.GetCreatedAt().AsTime()).To(Equal(id.CreatedAt))
	})

	Describe("ledger", func() {
		at := timestamppb.New(time.Date(2026, 12, 25, 7, 0, 0, 0, time.UTC))
		event := func(path string, delta float64) *gamev1alpha1.Event {
			return &gamev1alpha1.Event{Path: path, Timestamp: at, Delta: &gamev1alpha1.Number{Mantissa: delta}}
		}
		appendEvent := func(e *gamev1alpha1.Event) error {
			_, err := progress.Append(ctx, connect.NewRequest(&gamev1alpha1.AppendRequest{Event: e}))
			return err
		}
		stream := func(path string) (paths []string) {
			GinkgoHelper()
			res, err := progress.Stream(ctx, connect.NewRequest(&gamev1alpha1.StreamRequest{Path: path}))
			Expect(err).NotTo(HaveOccurred())
			for res.Receive() {
				Expect(res.Msg().GetEvent().GetTimestamp().AsTime()).To(Equal(at.AsTime()))
				paths = append(paths, res.Msg().GetEvent().GetPath())
			}
			Expect(res.Err()).NotTo(HaveOccurred())
			return paths
		}

		BeforeEach(func() {
			Expect(appendEvent(event("character/strength", 2))).To(Succeed())
			Expect(appendEvent(event("character/agility", 1))).To(Succeed())
			Expect(appendEvent(event("character/strength", 3))).To(Succeed())
		})

		It("folds the events at a path", func() {
			res, err := progress.Fold(ctx, connect.NewRequest(&gamev1alpha1.FoldRequest{Path: "character/strength"}))
			Expect(err).NotTo(HaveOccurred())
			Expect(convert.NumberFromProto(res.Msg.GetValue()).Float64()).To(Equal(5.0))
		})

		It("streams every event in append order", func() {
			Expect(stream("")).To(Equal([]string{"character/strength", "character/agility", "character/strength"}))
		})

		It("streams the events at one path", func() {
			Expect(stream("character/agility")).To(Equal([]string{"character/agility"}))
		})

		DescribeTable("rejects an event",
			func(e *gamev1alpha1.Event) {
				Expect(connect.CodeOf(appendEvent(e))).To(Equal(connect.CodeInvalidArgument))
			},
			Entry("with no timestamp", &gamev1alpha1.Event{Path: "a", Delta: &gamev1alpha1.Number{Mantissa: 1}}),
			Entry("with a negative delta", &gamev1alpha1.Event{Path: "a", Timestamp: at, Delta: &gamev1alpha1.Number{Mantissa: -1}}),
			Entry("with no path", &gamev1alpha1.Event{Timestamp: at, Delta: &gamev1alpha1.Number{Mantissa: 1}}),
		)
	})
})
