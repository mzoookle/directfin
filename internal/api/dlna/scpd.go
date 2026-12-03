package dlna

import "strings"

// compact declarations: action name, arguments (direction:name:related variable).
var contentActions = [][]string{{"Browse", "in:ObjectID:A_ARG_TYPE_ObjectID", "in:BrowseFlag:A_ARG_TYPE_BrowseFlag", "in:Filter:A_ARG_TYPE_Filter", "in:StartingIndex:A_ARG_TYPE_Index", "in:RequestedCount:A_ARG_TYPE_Count", "in:SortCriteria:A_ARG_TYPE_SortCriteria", "out:Result:A_ARG_TYPE_Result", "out:NumberReturned:A_ARG_TYPE_Count", "out:TotalMatches:A_ARG_TYPE_Count", "out:UpdateID:A_ARG_TYPE_UpdateID"}, {"GetSearchCapabilities", "out:SearchCaps:SearchCapabilities"}, {"GetSortCapabilities", "out:SortCaps:SortCapabilities"}, {"GetSystemUpdateID", "out:Id:SystemUpdateID"}}
var contentVariables = [][]string{{"A_ARG_TYPE_ObjectID", "string"}, {"A_ARG_TYPE_BrowseFlag", "string", "BrowseMetadata", "BrowseDirectChildren"}, {"A_ARG_TYPE_Filter", "string"}, {"A_ARG_TYPE_Index", "ui4"}, {"A_ARG_TYPE_Count", "ui4"}, {"A_ARG_TYPE_SortCriteria", "string"}, {"A_ARG_TYPE_Result", "string"}, {"A_ARG_TYPE_UpdateID", "ui4"}, {"SearchCapabilities", "string"}, {"SortCapabilities", "string"}, {"SystemUpdateID", "ui4"}}
var connectionActions = [][]string{{"GetProtocolInfo", "out:Source:SourceProtocolInfo", "out:Sink:SinkProtocolInfo"}, {"GetCurrentConnectionIDs", "out:ConnectionIDs:CurrentConnectionIDs"}, {"GetCurrentConnectionInfo", "in:ConnectionID:A_ARG_TYPE_ConnectionID", "out:RcsID:A_ARG_TYPE_RcsID", "out:AVTransportID:A_ARG_TYPE_AVTransportID", "out:ProtocolInfo:A_ARG_TYPE_ProtocolInfo", "out:PeerConnectionManager:A_ARG_TYPE_ConnectionManager", "out:PeerConnectionID:A_ARG_TYPE_ConnectionID", "out:Direction:A_ARG_TYPE_Direction", "out:Status:A_ARG_TYPE_ConnectionStatus"}}
var connectionVariables = [][]string{{"SourceProtocolInfo", "string"}, {"SinkProtocolInfo", "string"}, {"CurrentConnectionIDs", "string"}, {"A_ARG_TYPE_ConnectionID", "i4"}, {"A_ARG_TYPE_RcsID", "i4"}, {"A_ARG_TYPE_AVTransportID", "i4"}, {"A_ARG_TYPE_ProtocolInfo", "string"}, {"A_ARG_TYPE_ConnectionManager", "string"}, {"A_ARG_TYPE_Direction", "string", "Input", "Output"}, {"A_ARG_TYPE_ConnectionStatus", "string", "OK", "ContentFormatMismatch", "InsufficientBandwidth", "UnreliableChannel", "Unknown"}}

func scpd(actions, vars [][]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><scpd xmlns="urn:schemas-upnp-org:service-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><actionList>`)
	for _, a := range actions {
		b.WriteString("<action><name>" + a[0] + "</name><argumentList>")
		for _, v := range a[1:] {
			p := strings.Split(v, ":")
			b.WriteString("<argument><name>" + p[1] + "</name><direction>" + p[0] + "</direction><relatedStateVariable>" + p[2] + "</relatedStateVariable></argument>")
		}
		b.WriteString("</argumentList></action>")
	}
	b.WriteString("</actionList><serviceStateTable>")
	for _, v := range vars {
		b.WriteString(`<stateVariable sendEvents="no"><name>` + v[0] + "</name><dataType>" + v[1] + "</dataType>")
		if len(v) > 2 {
			b.WriteString("<allowedValueList>")
			for _, s := range v[2:] {
				b.WriteString("<allowedValue>" + s + "</allowedValue>")
			}
			b.WriteString("</allowedValueList>")
		}
		b.WriteString("</stateVariable>")
	}
	b.WriteString("</serviceStateTable></scpd>")
	return b.String()
}
