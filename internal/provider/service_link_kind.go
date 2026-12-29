package provider

import (
	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// The kinds as Terraform takes them. They are spelled with the SDK's constants, so
// a kind the API renames or drops breaks the build.
var (
	serviceLinkKindAirflow           = string(hyperfluid.ServiceLinkKindAirflow)
	serviceLinkKindContainerApp      = string(hyperfluid.ServiceLinkKindContainerApp)
	serviceLinkKindHfKeyValueCache   = string(hyperfluid.ServiceLinkKindHfKeyValueCache)
	serviceLinkKindHfRabbitMq        = string(hyperfluid.ServiceLinkKindHfRabbitMq)
	serviceLinkKindManagedPostgreSQL = string(hyperfluid.ServiceLinkKindManagedPostgreSQL)
	serviceLinkKindTrino             = string(hyperfluid.ServiceLinkKindTrino)
	serviceLinkKindKafka             = string(hyperfluid.ServiceLinkKindKafka)
	serviceLinkKindPipeline          = string(hyperfluid.ServiceLinkKindPipeline)
	serviceLinkKindHfVirtualMachine  = string(hyperfluid.ServiceLinkKindHfVirtualMachine)
	serviceLinkKindDevWorkstation    = string(hyperfluid.ServiceLinkKindDevWorkstation)
)

// serviceLinkAPIKinds is every kind the API knows, consumer or target.
var serviceLinkAPIKinds = []string{
	serviceLinkKindAirflow,
	serviceLinkKindContainerApp,
	serviceLinkKindHfKeyValueCache,
	serviceLinkKindHfRabbitMq,
	serviceLinkKindManagedPostgreSQL,
	serviceLinkKindTrino,
	serviceLinkKindKafka,
	serviceLinkKindPipeline,
	serviceLinkKindHfVirtualMachine,
	serviceLinkKindDevWorkstation,
}
