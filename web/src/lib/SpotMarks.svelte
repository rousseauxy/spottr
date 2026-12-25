<!-- What became of a spot here: sent, downloaded or failed; or probably in the library already. -->
<script>
  /** @type {{ spot: { Download?: string, InLibrary?: string } }} */
  let { spot } = $props();
</script>

{#if spot.Download === 'done'}
  <span class="badge bg-green-500/20 text-green-300" title="SABnzbd finished downloading this spot">✓ Downloaded</span>
{:else if spot.InLibrary}
  <span class="badge border border-green-500/40 text-green-400/90" title="{spot.InLibrary} is in your library, by its title">Probably have</span>
{/if}
{#if spot.Download === 'sent'}
  <span class="badge bg-orange-500/20 text-orange-300" title="Sent to SABnzbd, not finished yet">Sent</span>
{:else if spot.Download === 'failed'}
  <span class="badge bg-red-500/20 text-red-300" title="SABnzbd could not download this spot">Failed</span>
{/if}
