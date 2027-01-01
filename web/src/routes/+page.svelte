<script lang="ts">
	import { onMount } from 'svelte';

	type Summary = {
		customers_active: number;
		customers_isolated: number;
		invoices_unpaid: number;
		invoices_paid: number;
		revenue_paid: number;
		receivable_unpaid: number;
		jobs_pending: number;
		jobs_failed: number;
	};

	type Customer = {
		id: string;
		code: string;
		full_name: string;
		phone_e164: string;
		pppoe_username: string;
		router_id: string;
		plan_id: string;
		status: string;
		due_day: number;
	};

	type Invoice = {
		id: string;
		customer_id: string;
		invoice_number: string;
		due_date: string;
		dpp_amount: number;
		ppn_amount: number;
		total_amount: number;
		status: string;
	};

	type Plan = { id: string; name: string; dpp_amount: number; mikrotik_profile: string; isolir_profile: string };
	type SecretStatus = 'terisi' | 'perlu_diisi' | 'tidak_perlu';
	type Router = { id: string; name: string; host: string; api_port: number; username: string; is_active: boolean; secret_status: SecretStatus; secret_rotated_at: string; egress_status?: string };
	type ACSEndpoint = { id: string; name: string; base_url: string; auth_required: boolean; is_active: boolean; secret_status: SecretStatus; secret_rotated_at: string; egress_status?: string };
	type OLTDevice = { id: string; name: string; vendor: string; host: string; port: number; username: string; secret_status: SecretStatus; secret_rotated_at: string; egress_status?: string };
	type KMLRoute = { id: string; name: string; wavelength_nm: number; distance_km: number; total_loss_db: number; created_at: string };

	let token = $state('');
	let tenantSlug = $state('example-isp');
	let email = $state('');
	let password = $state('');
	let tab = $state<'customers' | 'invoices' | 'noc' | 'infra'>('customers');
	let notice = $state('');
	let errMsg = $state('');
	let loading = $state(false);

	let summary = $state<Summary | null>(null);
	let customers = $state<Customer[]>([]);
	let invoices = $state<Invoice[]>([]);
	let plans = $state<Plan[]>([]);
	let routers = $state<Router[]>([]);
	let acsEndpoints = $state<ACSEndpoint[]>([]);
	let olts = $state<OLTDevice[]>([]);
	let kmlRoutes = $state<KMLRoute[]>([]);

	let opticalView = $state<any>(null);
	let triageView = $state<any>(null);
	let budgetView = $state<any>(null);

	// Forms
	let custForm = $state({ code: '', full_name: '', phone_e164: '', pppoe_username: '', router_id: '', plan_id: '', due_day: 10 });
	let planForm = $state({ name: '', dpp_amount: 150000, mikrotik_profile: '20M', isolir_profile: 'ISOLIR' });
	let routerForm = $state({ name: '', host: '', api_port: 8728, username: 'valreta', secret: '' });
	let acsForm = $state({ name: '', base_url: '', secret: '', no_auth: false });
	let oltForm = $state({ name: '', vendor: 'ZTE_C320', host: '', port: 23, username: 'noc', secret: '' });
	// Ganti kredensial perangkat yang sudah ada (sekali tulis, ADMIN).
	let rotateTarget = $state<{ kind: 'routers' | 'olts' | 'acs/endpoints'; id: string; name: string } | null>(null);
	let rotateSecret = $state('');
	let budgetForm = $state({ distance_km: 2.0, wavelength_nm: 1310, splitter_ratio: '1:8' });
	let kmlFiles = $state<FileList | null>(null);
	let kmlName = $state('');
	let kmlWavelength = $state(1310);
	let kmlSplitter = $state('1:8');

	onMount(() => {
		const saved = localStorage.getItem('valreta_token');
		if (saved) {
			token = saved;
			void refreshAll();
		}
	});

	function secretLabel(status: SecretStatus): string {
		if (status === 'terisi') return 'Kredensial terisi';
		if (status === 'perlu_diisi') return 'Kredensial perlu diisi ulang';
		return 'Tanpa autentikasi';
	}

	function fmtRotated(v: string): string {
		if (!v) return '';
		const d = new Date(v);
		return Number.isNaN(d.getTime()) ? v : d.toLocaleString('id-ID');
	}

	async function submitRotate(e: Event) {
		e.preventDefault();
		if (!rotateTarget) return;
		errMsg = '';
		notice = '';
		try {
			await api(`/api/v1/${rotateTarget.kind}/${rotateTarget.id}/secret`, {
				method: 'PUT',
				body: JSON.stringify({ secret: rotateSecret })
			});
			notice = `Kredensial ${rotateTarget.name} diganti. Nilai lama langsung tidak berlaku.`;
			rotateTarget = null;
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		} finally {
			rotateSecret = '';
		}
	}

	function fmtIDR(v: number): string {
		return 'Rp ' + (v || 0).toLocaleString('id-ID');
	}

	async function api<T>(path: string, opts: RequestInit = {}): Promise<T> {
		const headers = new Headers(opts.headers);
		if (token) headers.set('Authorization', `Bearer ${token}`);
		if (opts.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
		const res = await fetch(path, { ...opts, headers });
		if (res.status === 401) {
			logout();
			throw new Error('Sesi berakhir, silakan login ulang');
		}
		const text = await res.text();
		const data = text ? JSON.parse(text) : {};
		if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
		return data as T;
	}

	async function login(e: Event) {
		e.preventDefault();
		errMsg = '';
		loading = true;
		try {
			const res = await api<{ token: string }>('/api/v1/auth/login', {
				method: 'POST',
				body: JSON.stringify({ tenant_slug: tenantSlug, email, password })
			});
			token = res.token;
			localStorage.setItem('valreta_token', token);
			password = '';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		} finally {
			loading = false;
		}
	}

	function logout() {
		token = '';
		localStorage.removeItem('valreta_token');
	}

	async function refreshAll() {
		errMsg = '';
		try {
			const [s, c, inv, p, r, acs, oltList, routes] = await Promise.all([
				api<Summary>('/api/v1/dashboard/summary'),
				api<{ items: Customer[] }>('/api/v1/customers?limit=100'),
				api<{ items: Invoice[] }>('/api/v1/invoices?limit=100'),
				api<{ items: Plan[] }>('/api/v1/plans'),
				api<{ items: Router[] }>('/api/v1/routers'),
				api<{ items: ACSEndpoint[] }>('/api/v1/acs/endpoints'),
				api<{ items: OLTDevice[] }>('/api/v1/olts'),
				api<{ items: KMLRoute[] }>('/api/v1/kml/routes?limit=50')
			]);
			summary = s;
			customers = c.items || [];
			invoices = inv.items || [];
			plans = p.items || [];
			routers = r.items || [];
			acsEndpoints = acs.items || [];
			olts = oltList.items || [];
			kmlRoutes = routes.items || [];
			if (!custForm.plan_id && plans.length) custForm.plan_id = plans[0].id;
			if (!custForm.router_id && routers.length) custForm.router_id = routers[0].id;
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function inspectOptical(custId: string) {
		errMsg = '';
		try {
			opticalView = await api(`/api/v1/customers/${custId}/optical`);
			tab = 'noc';
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function rebootCPE(custId: string) {
		errMsg = '';
		notice = '';
		try {
			await api(`/api/v1/customers/${custId}/cpe/reboot`, { method: 'POST' });
			notice = 'Perintah reboot CPE terkirim & tercatat di audit log.';
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function createACS(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			const payload = acsForm.no_auth
				? { name: acsForm.name, base_url: acsForm.base_url, auth_required: false }
				: { name: acsForm.name, base_url: acsForm.base_url, secret: acsForm.secret };
			await api('/api/v1/acs/endpoints', { method: 'POST', body: JSON.stringify(payload) });
			acsForm = { name: '', base_url: '', secret: '', no_auth: false };
			notice = 'Endpoint GenieACS ditambahkan.';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		} finally {
			acsForm.secret = '';
		}
	}

	async function createOLT(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			await api('/api/v1/olts', { method: 'POST', body: JSON.stringify(oltForm) });
			oltForm = { name: '', vendor: 'ZTE_C320', host: '', port: 23, username: 'noc', secret: '' };
			notice = 'OLT ditambahkan (mode read-only).';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		} finally {
			oltForm.secret = '';
		}
	}

	async function runOLTTriage(oltId: string) {
		errMsg = '';
		try {
			triageView = await api(`/api/v1/olts/${oltId}/triage`);
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function calcBudget(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			budgetView = await api('/api/v1/kml/link-budget', { method: 'POST', body: JSON.stringify(budgetForm) });
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function uploadKML(e: Event) {
		e.preventDefault();
		errMsg = '';
		if (!kmlFiles || !kmlFiles.length) return;
		const fd = new FormData();
		fd.append('file', kmlFiles[0]);
		if (kmlName) fd.append('name', kmlName);
		fd.append('wavelength_nm', String(kmlWavelength));
		fd.append('splitter_ratio', kmlSplitter);
		try {
			const res = await fetch('/api/v1/kml/routes', {
				method: 'POST',
				headers: { Authorization: `Bearer ${token}` },
				body: fd
			});
			const data = await res.json();
			if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
			budgetView = data.link_budget;
			kmlName = '';
			notice = `Rute ${data.route.name} tersimpan (${data.route.distance_km} km, ${data.route.total_loss_db} dB).`;
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function toggleIsolate(c: Customer) {
		errMsg = '';
		notice = '';
		const action = c.status === 'ISOLATED' ? 'unisolate' : 'isolate';
		try {
			await api(`/api/v1/customers/${c.id}/${action}`, { method: 'POST' });
			notice = `Perintah ${action.toUpperCase()} untuk ${c.pppoe_username} masuk antrean.`;
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function createCustomer(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			await api('/api/v1/customers', { method: 'POST', body: JSON.stringify(custForm) });
			custForm = { ...custForm, code: '', full_name: '', phone_e164: '', pppoe_username: '' };
			notice = 'Pelanggan ditambahkan.';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function issueInvoice(customerId: string) {
		errMsg = '';
		try {
			await api('/api/v1/invoices', { method: 'POST', body: JSON.stringify({ customer_id: customerId }) });
			notice = 'Invoice diterbitkan dengan snapshot PPN.';
			tab = 'invoices';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function createPlan(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			await api('/api/v1/plans', { method: 'POST', body: JSON.stringify(planForm) });
			planForm = { name: '', dpp_amount: 150000, mikrotik_profile: '20M', isolir_profile: 'ISOLIR' };
			notice = 'Paket dibuat.';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		}
	}

	async function createRouter(e: Event) {
		e.preventDefault();
		errMsg = '';
		try {
			await api('/api/v1/routers', { method: 'POST', body: JSON.stringify(routerForm) });
			routerForm = { name: '', host: '', api_port: 8728, username: 'valreta', secret: '' };
			notice = 'Router ditambahkan.';
			await refreshAll();
		} catch (e) {
			errMsg = (e as Error).message;
		} finally {
			routerForm.secret = '';
		}
	}

	async function downloadCSV() {
		const res = await fetch('/api/v1/invoices/export.csv', { headers: { Authorization: `Bearer ${token}` } });
		const blob = await res.blob();
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = 'valreta-invoices-tax.csv';
		a.click();
		URL.revokeObjectURL(url);
	}
</script>

{#snippet secretLine(status: SecretStatus, rotatedAt: string, egressStatus?: string)}
	<span class="badge {status === 'terisi' ? 'active' : status === 'perlu_diisi' ? 'unpaid' : ''}">{secretLabel(status)}</span>
	{#if egressStatus === 'alamat_ditolak'}<span class="badge unpaid">Alamat ditolak kebijakan koneksi keluar</span>{/if}
	{#if rotatedAt}<span class="muted">diganti {fmtRotated(rotatedAt)}</span>{/if}
{/snippet}

{#snippet rotateForm(kind: 'routers' | 'olts' | 'acs/endpoints')}
	{#if rotateTarget && rotateTarget.kind === kind}
		<form class="stack inline-form" onsubmit={submitRotate}>
			<strong>Ganti kredensial {rotateTarget.name}</strong>
			<input type="password" bind:value={rotateSecret} placeholder="Kredensial baru (sekali tulis)" autocomplete="new-password" required />
			<div class="muted">Nilai lama langsung tidak berlaku dan tidak pernah ditampilkan lagi.</div>
			<button class="btn primary">Simpan Kredensial Baru</button>
			<button type="button" class="btn ghost" onclick={() => { rotateTarget = null; rotateSecret = ''; }}>Batal</button>
		</form>
	{/if}
{/snippet}

<div class="shell">
	<header class="topbar">
		<div class="brand">
			<span class="dot"></span>
			<strong>Valreta</strong>
			<small>ISP Core</small>
		</div>
		{#if token}
			<div class="actions">
				<button class="btn ghost" onclick={() => refreshAll()}>Refresh</button>
				<button class="btn ghost" onclick={logout}>Keluar</button>
			</div>
		{/if}
	</header>

	{#if errMsg}<div class="alert error">{errMsg}</div>{/if}
	{#if notice}<div class="alert ok">{notice}</div>{/if}

	{#if !token}
		<form class="card login" onsubmit={login}>
			<h1>Masuk Operator ISP</h1>
			<label>Tenant Slug<input bind:value={tenantSlug} required placeholder="example-isp" /></label>
			<label>Email<input type="email" bind:value={email} required placeholder="admin@example.net" /></label>
			<label>Password<input type="password" bind:value={password} required /></label>
			<button class="btn primary" disabled={loading}>{loading ? 'Memverifikasi...' : 'Masuk'}</button>
		</form>
	{:else}
		{#if summary}
			<section class="kpis">
				<div class="kpi"><span>Pelanggan Aktif</span><strong>{summary.customers_active}</strong><small>{summary.customers_isolated} terisolir</small></div>
				<div class="kpi"><span>Pendapatan Lunas</span><strong>{fmtIDR(summary.revenue_paid)}</strong><small>{summary.invoices_paid} invoice</small></div>
				<div class="kpi"><span>Piutang Unpaid</span><strong>{fmtIDR(summary.receivable_unpaid)}</strong><small>{summary.invoices_unpaid} invoice</small></div>
				<div class="kpi"><span>Antrean MikroTik</span><strong>{summary.jobs_pending}</strong><small>{summary.jobs_failed} gagal</small></div>
			</section>
		{/if}

		<nav class="tabs">
			<button class:active={tab === 'customers'} onclick={() => (tab = 'customers')}>Pelanggan ({customers.length})</button>
			<button class:active={tab === 'invoices'} onclick={() => (tab = 'invoices')}>Tagihan ({invoices.length})</button>
			<button class:active={tab === 'noc'} onclick={() => (tab = 'noc')}>NOC & Fiber</button>
			<button class:active={tab === 'infra'} onclick={() => (tab = 'infra')}>Paket & Router</button>
		</nav>

		{#if tab === 'customers'}
			<section class="card">
				<h2>Daftar Pelanggan</h2>
				<div class="table-wrap">
					<table>
						<thead><tr><th>Kode</th><th>Nama / PPPoE</th><th>Status</th><th>Aksi</th></tr></thead>
						<tbody>
							{#each customers as c}
								<tr>
									<td>{c.code}</td>
									<td><strong>{c.full_name}</strong><div class="muted">{c.pppoe_username}</div></td>
									<td><span class="badge {c.status.toLowerCase()}">{c.status}</span></td>
									<td class="row-actions">
										<button class="btn sm" onclick={() => toggleIsolate(c)}>{c.status === 'ISOLATED' ? 'Un-isolir' : 'Isolir'}</button>
										<button class="btn sm ghost" onclick={() => inspectOptical(c.id)}>Optik</button>
										<button class="btn sm ghost" onclick={() => issueInvoice(c.id)}>+ Tagih</button>
									</td>
								</tr>
							{:else}
								<tr><td colspan="4" class="muted">Belum ada pelanggan.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>

				<form class="inline-form" onsubmit={createCustomer}>
					<h3>Tambah Pelanggan</h3>
					<div class="grid">
						<input bind:value={custForm.code} placeholder="Kode (CUST-001)" required />
						<input bind:value={custForm.full_name} placeholder="Nama Lengkap" required />
						<input bind:value={custForm.phone_e164} placeholder="WA 62812..." required />
						<input bind:value={custForm.pppoe_username} placeholder="PPPoE user" required />
						<select bind:value={custForm.plan_id} required>
							{#each plans as p}<option value={p.id}>{p.name} ({fmtIDR(p.dpp_amount)})</option>{/each}
						</select>
						<select bind:value={custForm.router_id} required>
							{#each routers as r}<option value={r.id}>{r.name} ({r.host})</option>{/each}
						</select>
						<input type="number" min="1" max="28" bind:value={custForm.due_day} placeholder="Tgl Tempo" required />
						<button class="btn primary" disabled={!plans.length || !routers.length}>Simpan Pelanggan</button>
					</div>
				</form>
			</section>
		{:else if tab === 'invoices'}
			<section class="card">
				<div class="card-head">
					<h2>Ledger Tagihan (Append-Only)</h2>
					<button class="btn ghost" onclick={downloadCSV}>Ekspor CSV Pajak</button>
				</div>
				<div class="table-wrap">
					<table>
						<thead><tr><th>No Invoice</th><th>Jatuh Tempo</th><th>DPP + PPN</th><th>Total</th><th>Status</th></tr></thead>
						<tbody>
							{#each invoices as inv}
								<tr>
									<td>{inv.invoice_number}</td>
									<td>{inv.due_date}</td>
									<td>{fmtIDR(inv.dpp_amount)} + {fmtIDR(inv.ppn_amount)}</td>
									<td><strong>{fmtIDR(inv.total_amount)}</strong></td>
									<td><span class="badge {inv.status.toLowerCase()}">{inv.status}</span></td>
								</tr>
							{:else}
								<tr><td colspan="5" class="muted">Belum ada invoice.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</section>
		{:else if tab === 'noc'}
			<section class="two-col">
				<div class="card">
					<h2>Korelasi Optik CPE & OLT</h2>
					{#if opticalView}
						<p><strong>{opticalView.full_name}</strong> (<code>{opticalView.pppoe_username}</code>) — Diagnosa: <span class="badge">{opticalView.diagnosis}</span></p>
						<ul class="list">
							<li>CPE (GenieACS): <code>{opticalView.cpe?.status}</code> {#if opticalView.cpe?.data} — RX {opticalView.cpe.data.rx_power_dbm ?? '-'} dBm · SSID {opticalView.cpe.data.ssid || '-'}{/if}</li>
							<li>OLT (FiberDoctor): <code>{opticalView.olt?.status}</code> {#if opticalView.olt?.data} — {opticalView.olt.data.onu_id} ({opticalView.olt.data.bucket}){/if}</li>
							{#if opticalView.cpe?.status === 'needs_secret' || opticalView.olt?.status === 'needs_secret'}
								<li class="muted">Sumber berstatus needs_secret belum dihubungi: ADMIN harus mengisi ulang kredensial perangkatnya.</li>
							{/if}
						</ul>
						<button class="btn sm" onclick={() => rebootCPE(opticalView.customer_id)}>Reboot CPE (Admin)</button>
					{:else}
						<p class="muted">Pilih tombol <strong>Optik</strong> di tab Pelanggan untuk mengecek status CPE & PON port OLT.</p>
					{/if}

					<h3 class="inline-form">GenieACS Endpoints (:7557)</h3>
					<ul class="list">
						{#each acsEndpoints as ep}
							<li>
								<strong>{ep.name}</strong> — <code>{ep.base_url}</code>
								{@render secretLine(ep.secret_status, ep.secret_rotated_at, ep.egress_status)}
								<button class="btn sm ghost" onclick={() => (rotateTarget = { kind: 'acs/endpoints', id: ep.id, name: ep.name })}>Ganti kredensial</button>
							</li>
						{/each}
					</ul>
					{@render rotateForm('acs/endpoints')}
					<form class="stack" onsubmit={createACS}>
						<input bind:value={acsForm.name} placeholder="Nama ACS (ACS-JKT5)" required />
						<input bind:value={acsForm.base_url} placeholder="http://192.0.2.10:7557" required />
						{#if !acsForm.no_auth}
							<input type="password" bind:value={acsForm.secret} placeholder="Kredensial ACS user:password (sekali tulis)" autocomplete="new-password" required />
						{/if}
						<label class="check"><input type="checkbox" bind:checked={acsForm.no_auth} /> ACS tanpa autentikasi</label>
						<button class="btn primary">Tambah ACS</button>
					</form>
				</div>

				<div class="card">
					<h2>OLT FiberDoctor (Read-Only)</h2>
					<ul class="list">
						{#each olts as o}
							<li>
								<strong>{o.name}</strong> ({o.vendor}) — {o.host}:{o.port}
								{@render secretLine(o.secret_status, o.secret_rotated_at, o.egress_status)}
								<button class="btn sm ghost" onclick={() => runOLTTriage(o.id)}>Triage</button>
								<button class="btn sm ghost" onclick={() => (rotateTarget = { kind: 'olts', id: o.id, name: o.name })}>Ganti kredensial</button>
							</li>
						{/each}
					</ul>
					{@render rotateForm('olts')}
					{#if triageView}
						<div class="inline-form">
							<strong>Triage {triageView.olt_name}</strong> (Read-Only: {triageView.read_only})
							<div class="muted">Kuat: {triageView.sop_counts?.kuat ?? 0} · Warning: {triageView.sop_counts?.warning ?? 0} · Kritis: {triageView.sop_counts?.kritis ?? 0} · LOS: {triageView.sop_counts?.los ?? 0}</div>
							{#each triageView.incidents || [] as inc}
								<div><span class="badge isolated">{inc.classification}</span> Port {inc.pon_port} ({inc.affected_onus} ONU)</div>
							{/each}
						</div>
					{/if}
					<form class="stack inline-form" onsubmit={createOLT}>
						<input bind:value={oltForm.name} placeholder="Nama OLT (OLT-Papringan)" required />
						<select bind:value={oltForm.vendor}>
							<option value="ZTE_C320">ZTE_C320</option>
							<option value="CDATA">CDATA</option>
						</select>
						<input bind:value={oltForm.host} placeholder="Host / IP" required />
						<input type="number" bind:value={oltForm.port} placeholder="Port (23)" required />
						<input bind:value={oltForm.username} placeholder="Username Read-Only" required />
						<input type="password" bind:value={oltForm.secret} placeholder="Password OLT (sekali tulis)" autocomplete="new-password" required />
						<button class="btn primary">Tambah OLT</button>
					</form>
				</div>
			</section>

			<section class="two-col" style="margin-top: 14px;">
				<div class="card">
					<h2>Upload Rute KML/KMZ (Maks 5 MB)</h2>
					<form class="stack" onsubmit={uploadKML}>
						<input type="file" accept=".kml,.kmz" bind:files={kmlFiles} required />
						<input bind:value={kmlName} placeholder="Nama Rute (opsional)" />
						<select bind:value={kmlWavelength}>
							<option value={1310}>1310 nm (0.35 dB/km)</option>
							<option value={1550}>1550 nm (0.22 dB/km)</option>
						</select>
						<select bind:value={kmlSplitter}>
							<option value="none">Tanpa Splitter</option>
							<option value="1:4">Splitter 1:4 (7.2 dB)</option>
							<option value="1:8">Splitter 1:8 (10.5 dB)</option>
							<option value="1:16">Splitter 1:16 (13.5 dB)</option>
							<option value="1:32">Splitter 1:32 (17.0 dB)</option>
						</select>
						<button class="btn primary">Upload & Hitung</button>
					</form>
					<ul class="list inline-form">
						{#each kmlRoutes as kr}<li><strong>{kr.name}</strong> — {kr.distance_km} km · {kr.total_loss_db} dB ({kr.wavelength_nm} nm)</li>{/each}
					</ul>
				</div>

				<div class="card">
					<h2>Kalkulator Link Budget</h2>
					<form class="stack" onsubmit={calcBudget}>
						<input type="number" step="0.1" min="0" bind:value={budgetForm.distance_km} placeholder="Jarak (km)" required />
						<select bind:value={budgetForm.wavelength_nm}>
							<option value={1310}>1310 nm</option>
							<option value={1550}>1550 nm</option>
						</select>
						<select bind:value={budgetForm.splitter_ratio}>
							<option value="none">Tanpa Splitter</option>
							<option value="1:4">Splitter 1:4</option>
							<option value="1:8">Splitter 1:8</option>
							<option value="1:16">Splitter 1:16</option>
							<option value="1:32">Splitter 1:32</option>
						</select>
						<button class="btn primary">Hitung Redaman</button>
					</form>
					{#if budgetView}
						<div class="inline-form">
							<strong>Total Loss: {budgetView.total_loss_db} dB</strong> <span class="badge">{budgetView.sop_status}</span>
							<div class="muted">Fiber {budgetView.fiber_loss_db} dB · Splice {budgetView.splice_loss_db} dB · Splitter {budgetView.splitter_loss_db} dB</div>
						</div>
					{/if}
				</div>
			</section>
		{:else}
			<section class="two-col">
				<div class="card">
					<h2>Paket Layanan</h2>
					<ul class="list">
						{#each plans as p}<li><strong>{p.name}</strong> — {fmtIDR(p.dpp_amount)} (MikroTik: <code>{p.mikrotik_profile}</code>)</li>{/each}
					</ul>
					<form class="stack" onsubmit={createPlan}>
						<input bind:value={planForm.name} placeholder="Nama Paket (Home 20M)" required />
						<input type="number" min="0" bind:value={planForm.dpp_amount} placeholder="DPP Rp" required />
						<input bind:value={planForm.mikrotik_profile} placeholder="Profil MikroTik" required />
						<input bind:value={planForm.isolir_profile} placeholder="Profil Isolir" required />
						<button class="btn primary">Tambah Paket</button>
					</form>
				</div>
				<div class="card">
					<h2>Router MikroTik</h2>
					<ul class="list">
						{#each routers as r}
							<li>
								<strong>{r.name}</strong> — {r.host}:{r.api_port} ({r.username})
								{@render secretLine(r.secret_status, r.secret_rotated_at, r.egress_status)}
								<button class="btn sm ghost" onclick={() => (rotateTarget = { kind: 'routers', id: r.id, name: r.name })}>Ganti kredensial</button>
							</li>
						{/each}
					</ul>
					{@render rotateForm('routers')}
					<form class="stack" onsubmit={createRouter}>
						<input bind:value={routerForm.name} placeholder="Nama Router (CCR-Core)" required />
						<input bind:value={routerForm.host} placeholder="Host / IP" required />
						<input type="number" bind:value={routerForm.api_port} placeholder="Port REST (8728/443)" required />
						<input bind:value={routerForm.username} placeholder="Username API" required />
						<input type="password" bind:value={routerForm.secret} placeholder="Password API Router (sekali tulis)" autocomplete="new-password" required />
						<button class="btn primary">Tambah Router</button>
					</form>
				</div>
			</section>
		{/if}
	{/if}
</div>

<style>
	:global(body) { margin: 0; font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #e2e8f0; }
	.shell { max-width: 1080px; margin: 0 auto; padding: 16px; }
	.topbar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; gap: 12px; flex-wrap: wrap; }
	.brand { display: flex; align-items: center; gap: 8px; font-size: 1.1rem; }
	.dot { width: 10px; height: 10px; border-radius: 999px; background: #10b981; }
	.brand small { color: #94a3b8; font-size: 0.78rem; }
	.kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 12px; margin-bottom: 16px; }
	.kpi, .card { background: #1e293b; border: 1px solid #334155; border-radius: 10px; padding: 14px; }
	.kpi span { display: block; font-size: 0.8rem; color: #94a3b8; }
	.kpi strong { display: block; font-size: 1.25rem; margin: 4px 0; }
	.kpi small { color: #94a3b8; font-size: 0.75rem; }
	.tabs { display: flex; gap: 8px; margin-bottom: 14px; flex-wrap: wrap; }
	.tabs button { background: #1e293b; color: #cbd5e1; border: 1px solid #334155; padding: 8px 14px; border-radius: 8px; cursor: pointer; min-height: 40px; }
	.tabs button.active { background: #0ea5e9; color: #0f172a; border-color: #0ea5e9; font-weight: 600; }
	.card-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; }
	.login { max-width: 400px; margin: 40px auto; display: grid; gap: 12px; }
	label { display: grid; gap: 4px; font-size: 0.85rem; color: #cbd5e1; }
	label.check { display: flex; align-items: center; gap: 8px; }
	label.check input { width: auto; min-height: auto; }
	input, select { background: #0f172a; color: #f8fafc; border: 1px solid #334155; border-radius: 6px; padding: 9px 10px; min-height: 38px; box-sizing: border-box; width: 100%; }
	.btn { border: 1px solid #334155; background: #334155; color: #f8fafc; border-radius: 6px; padding: 8px 12px; cursor: pointer; min-height: 38px; font-weight: 500; }
	.btn.primary { background: #10b981; border-color: #10b981; color: #052e16; font-weight: 700; }
	.btn.ghost { background: transparent; }
	.btn.sm { padding: 5px 10px; min-height: 32px; font-size: 0.82rem; }
	.table-wrap { overflow-x: auto; }
	table { width: 100%; border-collapse: collapse; margin-top: 8px; font-size: 0.9rem; }
	th, td { text-align: left; padding: 10px 8px; border-bottom: 1px solid #334155; }
	.row-actions { display: flex; gap: 6px; flex-wrap: wrap; }
	.badge { padding: 2px 8px; border-radius: 999px; font-size: 0.75rem; font-weight: 600; background: #334155; }
	.badge.active, .badge.paid { background: #064e3b; color: #6ee7b7; }
	.badge.isolated, .badge.unpaid { background: #7f1d1d; color: #fca5a5; }
	.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 8px; }
	.two-col { display: grid; grid-template-columns: repeat(auto-fit, minmax(290px, 1fr)); gap: 14px; }
	.stack { display: grid; gap: 8px; margin-top: 12px; }
	.inline-form { margin-top: 18px; padding-top: 14px; border-top: 1px solid #334155; }
	.muted { color: #94a3b8; font-size: 0.82rem; }
	.list { padding-left: 18px; margin: 8px 0; display: grid; gap: 6px; font-size: 0.9rem; }
	.alert { padding: 10px 12px; border-radius: 8px; margin-bottom: 12px; font-size: 0.9rem; }
	.alert.error { background: #7f1d1d; color: #fecaca; }
	.alert.ok { background: #064e3b; color: #a7f3d0; }
</style>
