package httpapi

import "net/http"

type route struct {
	method  string
	pattern string
	roles   []string
	public  bool
	handler func(*Server) http.HandlerFunc
}

var (
	adminOnly   = []string{"ADMIN"}
	adminAndOp  = []string{"ADMIN", "OPERATOR"}
	publicRoles = []string{"PUBLIC"}
)

// routeTable declares every route with its allowed roles. Every non-GET
// route must declare roles; a test enforces this.
var routeTable = []route{
	{"GET", "/healthz", publicRoles, true, func(s *Server) http.HandlerFunc { return s.handleHealthz }},
	{"POST", "/api/v1/auth/login", publicRoles, true, func(s *Server) http.HandlerFunc { return s.handleLogin }},
	{"POST", "/webhooks/xendit", publicRoles, true, func(s *Server) http.HandlerFunc { return s.handleXenditWebhook }},
	{"GET", "/api/v1/plans", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListPlans }},
	{"POST", "/api/v1/plans", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleCreatePlan }},
	{"GET", "/api/v1/routers", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListRouters }},
	{"POST", "/api/v1/routers", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleCreateRouter }},
	{"PUT", "/api/v1/routers/{id}/secret", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handlePutRouterSecret }},
	{"GET", "/api/v1/customers", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListCustomers }},
	{"POST", "/api/v1/customers", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleCreateCustomer }},
	{"POST", "/api/v1/customers/{id}/isolate", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleIsolateCustomer }},
	{"POST", "/api/v1/customers/{id}/unisolate", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleUnisolateCustomer }},
	{"GET", "/api/v1/customers/{id}/cpe", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleGetCustomerCPE }},
	{"POST", "/api/v1/customers/{id}/cpe/reboot", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleRebootCustomerCPE }},
	{"GET", "/api/v1/customers/{id}/optical", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleCustomerOptical }},
	{"GET", "/api/v1/acs/endpoints", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListACSEndpoints }},
	{"POST", "/api/v1/acs/endpoints", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleCreateACSEndpoint }},
	{"PUT", "/api/v1/acs/endpoints/{id}/secret", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handlePutACSSecret }},
	{"GET", "/api/v1/olts", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListOLTs }},
	{"POST", "/api/v1/olts", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleCreateOLT }},
	{"PUT", "/api/v1/olts/{id}/secret", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handlePutOLTSecret }},
	{"GET", "/api/v1/olts/{id}/triage", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleOLTTriage }},
	{"POST", "/api/v1/kml/routes", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleUploadKMLRoute }},
	{"GET", "/api/v1/kml/routes", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListKMLRoutes }},
	{"GET", "/api/v1/kml/routes/{id}", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleGetKMLRoute }},
	{"POST", "/api/v1/kml/link-budget", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleComputeLinkBudget }},
	{"GET", "/api/v1/dashboard/summary", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleDashboardSummary }},
	{"GET", "/api/v1/invoices", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleListInvoices }},
	{"POST", "/api/v1/invoices", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleCreateInvoice }},
	{"GET", "/api/v1/invoices/export.csv", adminAndOp, false, func(s *Server) http.HandlerFunc { return s.handleExportInvoicesCSV }},
	{"POST", "/api/v1/invoices/{id}/credit-note", adminOnly, false, func(s *Server) http.HandlerFunc { return s.handleCreateCreditNote }},
}
