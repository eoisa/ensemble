// Keep raw voice data off disk. The browser requests a 16 kHz AudioContext.
class EnsembleCapture extends AudioWorkletProcessor {
  constructor() {
    super()
    this.data = new Int16Array(1600)
    this.offset = 0
    this.port.onmessage = ({ data }) => {
      if (data === 'finish') {
        if (this.offset >= 64) this.port.postMessage(this.data.slice(0, this.offset).buffer)
        this.port.postMessage('finish')
      }
    }
  }
  process(inputs) {
    const samples = inputs[0]?.[0]
    if (!samples) return true
    for (const sample of samples) {
      this.data[this.offset++] = Math.trunc(Math.max(-1, Math.min(1, sample)) * 32767)
      if (this.offset === this.data.length) {
        this.port.postMessage(this.data.buffer, [this.data.buffer])
        this.data = new Int16Array(1600)
        this.offset = 0
      }
    }
    return true
  }
}
registerProcessor('ensemble-capture', EnsembleCapture)
