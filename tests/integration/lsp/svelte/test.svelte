<script lang="ts">
  let count: number = "zero";

  function increment(amount: number) {
    count += amount;
  }
</script>

<main>
  <button on:click={() => increment(1)}>
    Count: {count}
  </button>
</main>
