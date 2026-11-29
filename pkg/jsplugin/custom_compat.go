package jsplugin

// GetByChannelType returns the first plugin, in key order, that claims a
// built-in channel type. This deployment's task host still selects one plugin
// per channel type; upstream lets several plugins share a type.
func (g *RoutingGeneration) GetByChannelType(channelType int) (*LoadedPlugin, bool) {
	plugins := g.PluginsByChannelType(channelType)
	if len(plugins) == 0 {
		return nil, false
	}
	return plugins[0], true
}
