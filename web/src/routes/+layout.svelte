<script>
  import '../app.css';
  import { onMount } from 'svelte';
  import { writable } from 'svelte/store';
  import { loadConfig, getConfig, login, logout } from '#lib/config.js';
  import { page } from '$app/state';
  import { getQueueCount } from '#lib/api.js';
  /**
   * @typedef {Object} Props
   * @property {import('svelte').Snippet} [children]
   */

  /** @type {Props} */
  let { children } = $props();

  // Exported so child pages can read authenticated state reactively
  export const authStore = writable({ auth_required: false, authenticated: true });

  let queueCount = $state(0);
  let cfg = $state({ allow_adult: false, auth_required: false, authenticated: true });

  // Login modal state
  let showLogin = $state(false);
  let loginPassword = $state('');
  let loginError = $state('');
  let loginLoading = $state(false);

  onMount(async () => {
    cfg = await loadConfig();
    authStore.set({ auth_required: cfg.auth_required, authenticated: cfg.authenticated });
  });

  // Also behind a login proxy, where the app itself requires no sign-in.
  $effect(() => {
    if (!cfg.authenticated) return;
    refreshQueue();
    const t = setInterval(refreshQueue, 30_000);
    return () => clearInterval(t);
  });

  async function refreshQueue() {
    try {
      queueCount = await getQueueCount();
    } catch { queueCount = 0; }
  }

  async function doLogin() {
    loginLoading = true;
    loginError = '';
    try {
      await login(loginPassword);
      cfg = getConfig();
      authStore.set({ auth_required: cfg.auth_required, authenticated: cfg.authenticated });
      showLogin = false;
      loginPassword = '';
    } catch (e) {
      loginError = e.message;
    } finally {
      loginLoading = false;
    }
  }

  async function doLogout() {
    await logout();
    cfg = getConfig();
    authStore.set({ auth_required: cfg.auth_required, authenticated: cfg.authenticated });
    queueCount = 0;
  }

  function onLoginKeydown(e) {
    if (e.key === 'Enter') doLogin();
    if (e.key === 'Escape') { showLogin = false; loginPassword = ''; loginError = ''; }
  }
</script>

<div class="min-h-screen flex flex-col">
  <!-- Header -->
  <header class="sticky top-0 z-40 border-b border-[#2a2d3a] bg-[#0f1117]/95 backdrop-blur-sm supports-backdrop-filter:bg-[#0f1117]/80">
    <div class="max-w-7xl mx-auto px-4 h-14 flex items-center gap-4">
      <a href="/" class="flex items-center gap-2 shrink-0">
        <img src="/favicon.svg?v=2" alt="" class="w-7 h-7" />
        <span class="text-orange-500 text-xl font-bold tracking-tight">Spottr</span>
      </a>

      <div class="flex-1"></div>

      <!-- Downloads, with the length of SABnzbd's queue (authenticated only) -->
      {#if cfg.authenticated}
        <a href="/downloads" aria-current={page.url.pathname === '/downloads' ? 'page' : undefined}
           class="flex items-center gap-1.5 text-sm text-slate-400 hover:text-slate-200 aria-[current=page]:text-orange-400 transition-colors">
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2"
              d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4"/>
          </svg>
          Downloads
          {#if queueCount > 0}
            <span class="bg-orange-500 text-white text-xs font-bold px-1.5 py-0.5 rounded-full">{queueCount}</span>
          {/if}
        </a>
      {/if}

      <!-- Auth button -->
      {#if cfg.auth_required}
        {#if cfg.authenticated}
          <button onclick={doLogout}
            class="text-sm text-slate-500 hover:text-slate-300 transition-colors px-2 py-1 rounded-sm">
            Sign out
          </button>
        {:else}
          <button onclick={() => showLogin = true}
            class="text-sm font-medium bg-orange-500 hover:bg-orange-400 text-white px-3 py-1.5 rounded-lg transition-colors">
            Sign in
          </button>
        {/if}
      {/if}
    </div>
  </header>

  <!-- Page content -->
  <main class="flex-1">
    {@render children?.()}
  </main>
</div>

<!-- Login modal -->
{#if showLogin}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-xs"
       onclick={(e) => { if (e.target === e.currentTarget) { showLogin = false; loginPassword = ''; loginError = ''; } }}>
    <div class="bg-[#1a1d27] border border-[#2a2d3a] rounded-2xl p-8 w-full max-w-sm shadow-2xl">
      <h2 class="text-lg font-semibold text-slate-100 mb-1">Sign in</h2>
      <p class="text-sm text-slate-500 mb-5">Enter your password to continue</p>

      <input
        type="password"
        bind:value={loginPassword}
        onkeydown={onLoginKeydown}
        placeholder="Password"
        {@attach (node) => node.focus()}
        class="input w-full mb-3"
      />

      {#if loginError}
        <p class="text-sm text-red-400 mb-3">{loginError}</p>
      {/if}

      <button
        onclick={doLogin}
        disabled={loginLoading || !loginPassword}
        class="w-full py-2.5 rounded-lg font-medium text-sm transition-colors
               {loginLoading || !loginPassword
                 ? 'bg-slate-700 text-slate-500 cursor-not-allowed'
                 : 'bg-orange-500 hover:bg-orange-400 text-white'}">
        {loginLoading ? 'Signing in…' : 'Sign in'}
      </button>
    </div>
  </div>
{/if}

