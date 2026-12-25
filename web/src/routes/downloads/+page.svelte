<script>
  import { getDownloads } from '#lib/api.js';
  import { formatSize } from '#lib/format.js';

  let items = $state.raw(null);
  let paused = $state(false);
  let error = $state('');

  const active = $derived(items?.filter((i) => i.state === 'queued' || i.state === 'busy') ?? []);
  const finished = $derived(items?.filter((i) => i.state === 'done' || i.state === 'failed') ?? []);

  async function refresh() {
    try {
      const res = await getDownloads();
      items = res.items;
      paused = res.paused;
      error = '';
    } catch (e) {
      error = e.message;
    }
  }

  // Not while the tab is hidden: nobody is watching the bar.
  $effect(() => {
    refresh();
    const t = setInterval(() => { if (!document.hidden) refresh(); }, 5000);
    return () => clearInterval(t);
  });

  const when = (s) => new Date(s * 1000).toLocaleString('en-GB', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
</script>

<svelte:head>
  <title>Downloads · Spottr</title>
</svelte:head>

{#snippet name(item)}
  {#if item.spot_id}
    <a href="/spots/{item.spot_id}" class="font-medium text-slate-100 hover:text-orange-400 transition-colors wrap-anywhere">{item.name}</a>
  {:else}
    <span class="font-medium text-slate-300 wrap-anywhere">{item.name}</span>
  {/if}
{/snippet}

<div class="max-w-4xl mx-auto px-4 py-6">
  <h1 class="text-lg font-semibold text-slate-100 mb-4">Downloads</h1>

  {#if error}
    <div class="card p-4 mb-4 text-red-400">{error}</div>
  {/if}

  {#if !items && !error}
    <div class="card p-4 animate-pulse"><div class="h-4 bg-slate-700/60 rounded-sm w-1/2"></div></div>
  {:else if items}
    {#if paused}
      <div class="card p-3 mb-4 text-sm text-orange-300">SABnzbd is paused.</div>
    {/if}

    <h2 class="text-xs text-slate-500 uppercase tracking-wider mb-2">Now</h2>
    {#if active.length}
      <div class="space-y-px rounded-xl overflow-hidden border border-[#2a2d3a] mb-6">
        {#each active as item (item.id)}
          <div class="bg-[#1a1d27] px-4 py-3">
            <div class="leading-snug">{@render name(item)}</div>
            {#if item.state === 'queued'}
              <div class="h-1.5 rounded-full bg-slate-700/60 mt-2 overflow-hidden" role="progressbar" aria-label={item.name}
                   aria-valuenow={item.percent} aria-valuemin="0" aria-valuemax="100">
                <div class="h-full bg-orange-500 transition-[width] duration-500" style:width="{item.percent}%"></div>
              </div>
            {/if}
            <div class="flex flex-wrap gap-x-3 mt-1.5 text-xs text-slate-500 tabular-nums">
              <span class="text-slate-400">{item.status}{item.state === 'queued' ? ` · ${item.percent}%` : ''}</span>
              <span>{formatSize(item.size)}</span>
              {#if item.state === 'queued' && item.status === 'Downloading'}<span>{item.time_left} left</span>{/if}
              {#if item.category && item.category !== '*'}<span>{item.category}</span>{/if}
            </div>
          </div>
        {/each}
      </div>
    {:else}
      <div class="card p-4 mb-6 text-sm text-slate-500">Nothing is downloading.</div>
    {/if}

    {#if finished.length}
      <h2 class="text-xs text-slate-500 uppercase tracking-wider mb-2">Finished</h2>
      <div class="space-y-px rounded-xl overflow-hidden border border-[#2a2d3a]">
        {#each finished as item (item.id)}
          <div class="bg-[#1a1d27] px-4 py-3">
            <div class="leading-snug">{@render name(item)}</div>
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 mt-1.5 text-xs text-slate-500 tabular-nums">
              {#if item.state === 'done'}
                <span class="badge bg-green-500/20 text-green-300">✓ Downloaded</span>
              {:else}
                <span class="badge bg-red-500/20 text-red-300">Failed</span>
              {/if}
              <span>{when(item.finished)}</span>
              <span>{formatSize(item.size)}</span>
              {#if item.category && item.category !== '*'}<span>{item.category}</span>{/if}
            </div>
            {#if item.detail}<p class="mt-1 text-xs text-red-400/90 wrap-anywhere">{item.detail}</p>{/if}
          </div>
        {/each}
      </div>
    {/if}
  {/if}
</div>
