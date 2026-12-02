package server

import (
	context "context"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	grpc_prometheus "github.com/grpc-ecosystem/go-grpc-prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/metno/forti/internal/internalprotocol"
	"github.com/metno/forti/rawdataforecaster/internal/health"
	"github.com/metno/forti/rawdataforecaster/internal/server/config"
	"github.com/metno/forti/rawdataforecaster/internal/server/forecast"
)

func Run(conf *config.Configuration, port int) error {

	server, err := newForecastServer(conf)
	if err != nil {
		return err
	}

	listenAddress := fmt.Sprintf(":%d", port)
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", listenAddress))
	if err != nil {
		return err
	}

	s := grpc.NewServer(
		grpc.UnaryInterceptor(grpc_prometheus.UnaryServerInterceptor),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      15 * time.Second,
			MaxConnectionAgeGrace: time.Second,
		}),
	)
	internalprotocol.RegisterForecasterServer(s, server)
	grpc_health_v1.RegisterHealthServer(s, health.NewServer())

	grpc_prometheus.EnableHandlingTimeHistogram()
	grpc_prometheus.Register(s)

	log.Printf("listening on %s", listenAddress)

	return s.Serve(lis)
}

type forecastServer struct {
	internalprotocol.UnimplementedForecasterServer
	forecast *forecast.Forecast
}

func newForecastServer(conf *config.Configuration) (*forecastServer, error) {
	forecast, err := forecast.New(conf)
	if err != nil {
		return nil, err
	}

	return &forecastServer{
		forecast: forecast,
	}, nil
}

func (s *forecastServer) GetForecast(ctx context.Context, in *internalprotocol.GetForecastRequest) (*internalprotocol.Forecast, error) {
	// var err error
	// defer func() {
	// 	status := "ok"
	// 	if err != nil {
	// 		status = err.Error()
	// 	}
	// 	log.Printf("lat=%v lon=%v: %s", in.Latitude, in.Longitude, status)
	// }()

	locationData, err := s.forecast.Get(in.Latitude, in.Longitude)
	if err != nil {
		if errors.Is(err, forecast.ErrOutsideAllGrids) {
			return &internalprotocol.Forecast{
				ForecastStatus: internalprotocol.ForecastStatus_OutsideAllGrids,
				ForecastMeta: &internalprotocol.ForecastMeta{
					GridLocation: &internalprotocol.Location{
						Latitude:  in.Latitude,
						Longitude: in.Longitude,
					},
				},
			}, nil
		} else if errors.Is(err, forecast.ErrPointTooFarAway) {
			return &internalprotocol.Forecast{
				ForecastStatus: internalprotocol.ForecastStatus_PointTooFarAway,
				ForecastMeta: &internalprotocol.ForecastMeta{
					GridLocation: &internalprotocol.Location{
						Latitude:  in.Latitude,
						Longitude: in.Longitude,
					},
				},
			}, nil
		}
		return nil, err
	}

	var dataSize int
	var parameterCount int
	for _, data := range locationData.Data {
		dataSize += len(data.Data)
		parameterCount += len(data.ParameterMeta)
	}
	values := make([]float32, 0, dataSize)
	gridLocation := internalprotocol.Location{
		Latitude:  locationData.GridLocation.Lat,
		Longitude: locationData.GridLocation.Long,
	}

	parameterMeta := make([]*internalprotocol.ParameterMeta, 0, parameterCount)

	for _, data := range locationData.Data {
		for parameter, meta := range data.ParameterMeta {
			times := make([]*timestamppb.Timestamp, len(meta.Times))
			for i, t := range meta.Times {
				times[i] = timestamppb.New(t)
			}
			pm := &internalprotocol.ParameterMeta{
				Parameter: parameter,
				Units:     meta.Units,
				SliceFrom: int32(meta.SliceFrom + len(values)),
				Times:     times,
			}
			parameterMeta = append(parameterMeta, pm)
		}

		values = append(values, data.Data...)
	}

	forecast := internalprotocol.Forecast{
		ForecastStatus: internalprotocol.ForecastStatus_OK,
		ForecastMeta: &internalprotocol.ForecastMeta{
			UpdatedAt:    timestamppb.New(locationData.Meta.UpdatedAt),
			NextUpdate:   timestamppb.New(locationData.Meta.NextUpdate),
			GridLocation: &gridLocation,
		},
		ParameterMeta: parameterMeta,
		Data:          values,
	}

	return &forecast, nil
}
