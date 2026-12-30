export type Reviews = { slots: number; large: boolean }

export function ScaleReviewFields({
  value,
  maximum,
  update,
}: {
  value?: Reviews
  maximum: number
  update: (next?: Reviews) => void
}) {
  if (maximum <= 16) return null
  return (
    <>
      <label className="check">
        <input
          type="checkbox"
          checked={!!value}
          onChange={(e) =>
            update(e.target.checked ? { slots: Math.min(100, maximum), large: false } : undefined)
          }
        />
        Suggest larger limits when all worker slots are in use
      </label>
      {value && (
        <div className="windowFields scaleReviewFields">
          <label>
            Highest limit to suggest
            <input
              type="number"
              step={1}
              min={17}
              max={maximum}
              value={value.slots || ''}
              onChange={(e) => update({ slots: Number(e.target.value), large: false })}
            />
          </label>
          <small>
            Starts with 16 slots. You decide on each increase separately. The team continues at its
            current limit while you decide. Declining or pausing ends these suggestions.
          </small>
          {value.slots > 1000 && (
            <label className="check">
              <input
                type="checkbox"
                checked={value.large}
                onChange={(e) => update({ ...value, large: e.target.checked })}
              />
              Allow requests above 1,000 slots. I still need to approve each increase.
            </label>
          )}
        </div>
      )}
    </>
  )
}
