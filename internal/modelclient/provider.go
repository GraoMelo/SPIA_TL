package modelclient

const (
	ProviderDeterministic  = "deterministic"
	ProviderEncoderfile    = "encoderfile"
	ProviderEncoderfileWSL = "encoderfile-wsl"
	ProviderONNXDirect     = "onnxdirect"
)

type Provider interface {
	Name() string
}
