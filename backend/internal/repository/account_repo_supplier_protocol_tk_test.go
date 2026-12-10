package repository

import (
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSupplierVerifiedProtocolForAccount_ChannelTypes(t *testing.T) {
	anthropicAcc := &service.Account{
		Platform:    service.PlatformNewAPI,
		Type:        service.AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeAnthropic,
	}
	require.Equal(t, protocolrouter.ProtocolMessages, supplierVerifiedProtocolForAccount(anthropicAcc))

	geminiAcc := &service.Account{
		Platform:    service.PlatformNewAPI,
		Type:        service.AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeGemini,
	}
	require.Equal(t, protocolrouter.ProtocolGeminiGenerateContent, supplierVerifiedProtocolForAccount(geminiAcc))

	openaiAcc := &service.Account{
		Platform:    service.PlatformNewAPI,
		Type:        service.AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeOpenAI,
	}
	require.Equal(t, protocolrouter.ProtocolChatCompletions, supplierVerifiedProtocolForAccount(openaiAcc))
}
