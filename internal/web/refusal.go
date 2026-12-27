package web

// The sentence for an unknown context is extension.UnknownClusterText, so an
// extension can say it too.

// known reports whether a name arriving from outside resolves to a context this
// console serves, through cluster.Manager.Resolve: a context name arrives in
// three spellings, two of them not the kubeconfig's.
func (s *Server) known(name string) bool {
	_, ok := s.clusters.Resolve(name)
	return ok
}
