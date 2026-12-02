<script setup vapor lang="ts">
// The picture in the hero: the product, drawn by the components an app is
// made of, with made-up numbers. It is a picture, not a control: nothing in
// it takes a press or the keyboard, and a screen reader is told what it
// shows in a sentence. Replace it with your product, or with an image.
const orders = [
  { customer: 'Northline Cycles', total: '$262', status: 'Paid', tone: 'success' as const },
  { customer: 'Brightside Books', total: '$299', status: 'Shipped', tone: 'primary' as const },
  { customer: 'Harbor & Co', total: '$151', status: 'Waiting', tone: 'warning' as const },
  { customer: 'Juniper Tea', total: '$77', status: 'Paid', tone: 'success' as const },
]
const week = [1180, 1420, 1310, 1760, 1690, 2240, 2620]
</script>

<template>
  <figure class="preview">
    <div inert>
      <Stack :gap="3">
        <Grid :cols="2">
          <StatCard label="Orders today" :value="38" :delta="12" description="vs yesterday" />
          <StatCard label="Waiting to be paid" :value="5" />
        </Grid>
        <Card>
          <template #header>Revenue this week</template>
          <Sparkline class="preview__line" :values="week" label="Revenue this week" area />
        </Card>
        <Card>
          <template #header>Latest orders</template>
          <Stack :gap="3">
            <Stack v-for="order in orders" :key="order.customer" direction="row" justify="between" align="center" :gap="3">
              <span>{{ order.customer }}</span>
              <Stack direction="row" :gap="3" align="center">
                <span>{{ order.total }}</span>
                <Badge :label="order.status" :tone="order.tone" variant="soft" />
              </Stack>
            </Stack>
          </Stack>
        </Card>
      </Stack>
    </div>
    <figcaption class="weft-visually-hidden">
      A picture of the product: today’s orders and those waiting to be paid, this week’s revenue rising, and the four latest orders, each paid, shipped or waiting.
    </figcaption>
  </figure>
</template>

<style>
.preview {
  margin: 0;
  text-align: start;
}
/* A sparkline is 40px tall unless told otherwise; in the picture it has room. */
.preview__line { block-size: 6rem; }
</style>
