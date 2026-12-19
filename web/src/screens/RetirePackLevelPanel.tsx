import { useRef, useState } from "react";
import { retirePackLevel, toApiError } from "../api";
import type { ApiError } from "../api";
import { Form, FormRow, InlineSuccess, SubmitButton, TextField } from "../components/formkit";
import { ProblemAlert } from "../components/ProblemAlert";
import { packLabel } from "../lib";
import type { PackLevelDefinition } from "../types";
import { PACK_PROBLEM_LEADS } from "./packagingCopy";

/**
 * Confirms and sends POST /products/{sku}/pack-levels/{level}/retirements. Retiring
 * end-dates the level: its GTIN stays resolvable (inactive) and is never
 * assigned again. Retirement is top-down (ADR 0017): a level that an active
 * level above contains is refused with pack-level-in-use, never cascaded. The
 * panel stays on screen after success so the confirmation is readable.
 */
export function RetirePackLevelPanel({
  sku,
  def,
  onClose,
  onRetired,
}: {
  sku: string;
  def: PackLevelDefinition;
  onClose: () => void;
  onRetired: () => void;
}) {
  const [reason, setReason] = useState("");
  // One Idempotency-Key per logical submit: a retry reuses it, new input or a success mints a new one.
  const keyRef = useRef(crypto.randomUUID());
  const [problem, setProblem] = useState<ApiError | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async () => {
    setProblem(null);
    setSaving(true);
    try {
      const res = await retirePackLevel(sku, def.level, reason.trim() || undefined, keyRef.current);
      keyRef.current = crypto.randomUUID();
      setDone(`${packLabel(res.level, res.unitsPerPack)} (${res.gtin}) retired (version ${res.version}).`);
      onRetired();
    } catch (err) {
      const e = toApiError(err);
      // pack-level-in-use is stored under its key (FINAL): once the parent is retired, the next
      // submit is a new request and needs a new key, or it would replay the refusal.
      if (e.slug === "pack-level-in-use") keyRef.current = crypto.randomUUID();
      setProblem(e);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Form label={`Retire ${def.level}`} onSubmit={submit}>
      <div style={{ fontSize: "var(--wh-font-size-sm)" }}>
        Retire <strong>{packLabel(def.level, def.unitsPerPack)}</strong> (GTIN <code>{def.gtin}</code>)? The GTIN keeps
        resolving as retired and is never reused. Levels above it are not retired: a level that an active level
        above still contains cannot be retired until that level is retired first.
      </div>
      <FormRow>
        <TextField
          label="Reason"
          value={reason}
          onChange={(v) => {
            keyRef.current = crypto.randomUUID();
            setReason(v);
          }}
          hint="Optional, up to 200 characters; defaults to “retired”"
        />
        {!done && <SubmitButton disabled={saving}>{saving ? "Retiring…" : `Retire ${def.level}`}</SubmitButton>}
        <SubmitButton type="button" secondary onClick={onClose}>
          {done ? "Close" : "Cancel"}
        </SubmitButton>
      </FormRow>
      {problem && <ProblemAlert error={problem} lead={PACK_PROBLEM_LEADS[problem.slug]} />}
      <InlineSuccess message={done} />
    </Form>
  );
}
