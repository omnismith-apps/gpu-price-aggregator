package catalog

// Provider is one provider record: Key is its external key.
type Provider struct {
	Key, Name, Website, AuthMode string
}

// Providers are the 4 provider records. AuthMode is a list option of auth_mode.
var Providers = []Provider{
	{Key: "vast", Name: "Vast.ai", Website: "https://vast.ai", AuthMode: "Free key"},
	{Key: "runpod", Name: "RunPod", Website: "https://www.runpod.io", AuthMode: "None"},
	{Key: "aws", Name: "AWS", Website: "https://aws.amazon.com", AuthMode: "None"},
	{Key: "vultr", Name: "Vultr", Website: "https://www.vultr.com", AuthMode: "None"},
}
