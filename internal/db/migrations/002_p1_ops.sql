-- G-NET Engine P1 Operations Schema (GenieACS NBI, FiberDoctor OLT, KML Routes)

CREATE TABLE IF NOT EXISTS acs_endpoints (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    base_url TEXT NOT NULL,
    secret_ref TEXT NOT NULL DEFAULT '',
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cpe_audit_logs (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    customer_id TEXT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    device_id TEXT NOT NULL,
    action TEXT NOT NULL CHECK(action IN ('REBOOT')),
    actor_id TEXT NOT NULL,
    result TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS olt_devices (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    vendor TEXT NOT NULL CHECK(vendor IN ('ZTE_C320','CDATA')),
    host TEXT NOT NULL,
    port INTEGER NOT NULL DEFAULT 23,
    username TEXT NOT NULL,
    secret_ref TEXT NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kml_routes (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    wavelength_nm INTEGER NOT NULL CHECK(wavelength_nm IN (1310,1550)),
    distance_km REAL NOT NULL,
    total_loss_db REAL NOT NULL,
    geojson_summary TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_acs_endpoints_tenant ON acs_endpoints(tenant_id, is_active);
CREATE INDEX IF NOT EXISTS idx_cpe_audit_tenant_cust ON cpe_audit_logs(tenant_id, customer_id, created_at);
CREATE INDEX IF NOT EXISTS idx_olt_devices_tenant ON olt_devices(tenant_id, is_active);
CREATE INDEX IF NOT EXISTS idx_kml_routes_tenant ON kml_routes(tenant_id, created_at);
