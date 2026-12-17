package awsspot

// gpuSize is the GPU hardware of one EC2 instance size.
type gpuSize struct {
	GPU    string
	Count  int
	VRAMGB float64
}

// instances maps the EC2 GPU instance sizes of the families p3, p3dn, p4d,
// p4de, p5, p5e, p5en, g4dn, g5, g6, g6e and gr6 to their GPUs. Source: the
// AWS instance-type documentation ("Accelerated computing" specifications).
// VRAMGB is per GPU.
var instances = map[string]gpuSize{
	"p3.2xlarge":    {"Tesla V100-SXM2-16GB", 1, 16},
	"p3.8xlarge":    {"Tesla V100-SXM2-16GB", 4, 16},
	"p3.16xlarge":   {"Tesla V100-SXM2-16GB", 8, 16},
	"p3dn.24xlarge": {"Tesla V100-SXM2-32GB", 8, 32},
	"p4d.24xlarge":  {"A100-SXM4-40GB", 8, 40},
	"p4de.24xlarge": {"A100-SXM4-80GB", 8, 80},
	"p5.4xlarge":    {"H100 SXM", 1, 80},
	"p5.48xlarge":   {"H100 SXM", 8, 80},
	"p5e.48xlarge":  {"H200", 8, 141},
	"p5en.48xlarge": {"H200", 8, 141},
	"g4dn.xlarge":   {"T4", 1, 16},
	"g4dn.2xlarge":  {"T4", 1, 16},
	"g4dn.4xlarge":  {"T4", 1, 16},
	"g4dn.8xlarge":  {"T4", 1, 16},
	"g4dn.16xlarge": {"T4", 1, 16},
	"g4dn.12xlarge": {"T4", 4, 16},
	"g4dn.metal":    {"T4", 8, 16},
	"g5.xlarge":     {"A10G", 1, 24},
	"g5.2xlarge":    {"A10G", 1, 24},
	"g5.4xlarge":    {"A10G", 1, 24},
	"g5.8xlarge":    {"A10G", 1, 24},
	"g5.16xlarge":   {"A10G", 1, 24},
	"g5.12xlarge":   {"A10G", 4, 24},
	"g5.24xlarge":   {"A10G", 4, 24},
	"g5.48xlarge":   {"A10G", 8, 24},
	"g6.xlarge":     {"L4", 1, 24},
	"g6.2xlarge":    {"L4", 1, 24},
	"g6.4xlarge":    {"L4", 1, 24},
	"g6.8xlarge":    {"L4", 1, 24},
	"g6.16xlarge":   {"L4", 1, 24},
	"g6.12xlarge":   {"L4", 4, 24},
	"g6.24xlarge":   {"L4", 4, 24},
	"g6.48xlarge":   {"L4", 8, 24},
	"g6e.xlarge":    {"L40S", 1, 48},
	"g6e.2xlarge":   {"L40S", 1, 48},
	"g6e.4xlarge":   {"L40S", 1, 48},
	"g6e.8xlarge":   {"L40S", 1, 48},
	"g6e.16xlarge":  {"L40S", 1, 48},
	"g6e.12xlarge":  {"L40S", 4, 48},
	"g6e.24xlarge":  {"L40S", 4, 48},
	"g6e.48xlarge":  {"L40S", 8, 48},
	"gr6.4xlarge":   {"L4", 1, 24},
	"gr6.8xlarge":   {"L4", 1, 24},
}
