// A refresh click must stay visible even when the backend answers immediately.
// The caller sets its busy state and passes the work through this helper, which
// keeps that state active for a short minimum before it clears.
export const minimumSpinMs = 450;

export async function withMinimumSpin<T>(
    work: Promise<T>,
    duration = minimumSpinMs
): Promise<T> {
    const started = Date.now();
    try {
        return await work;
    } finally {
        const remaining = duration - (Date.now() - started);
        if (remaining > 0) {
            await new Promise<void>(resolve => setTimeout(resolve, remaining));
        }
    }
}
