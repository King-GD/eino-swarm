import { useLayoutEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { WorkdirInput } from "@/components/app/workdir-input"
import { InstructionReview } from "./instruction-review"
import { api, ApiError, type ProjectPatch } from "@/lib/api"
import type { Project } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { errorMessage, toastError, useToasts } from "@/store/toasts"

/** Create or edit one project: its instruction, its working directory and
 *  whether it remembers anything. */
interface ProjectDialogProps {
  open: boolean
  /** Undefined creates a project; a project edits it. */
  project?: Project
  /** False when memory is off for the whole install, so the per-project
   *  switch does not promise something the app will not do. */
  memoryAvailable: boolean
  onOpenChange: (open: boolean) => void
  onSave: (patch: ProjectPatch) => Promise<Project>
  onCreated?: (id: string) => Promise<void>
}

export function ProjectDialog(props: ProjectDialogProps) {
  return props.open ? <ProjectForm key={props.project?.id ?? "new"} {...props} /> : null
}

function ProjectForm({ open, project: initial, memoryAvailable, onOpenChange, onSave, onCreated }: ProjectDialogProps) {
  const t = useT()
  const active = useRef(false)
  const [project] = useState(initial)
  const [name, setName] = useState(project?.name ?? "")
  const [prompt, setPrompt] = useState(project?.system_prompt ?? "")
  const [workdir, setWorkdir] = useState(project?.workdir ?? "")
  const [memory, setMemory] = useState(project?.memory_enabled ?? memoryAvailable)
  const [saving, setSaving] = useState(false)
  const [choosingWorkdir, setChoosingWorkdir] = useState(false)
  const [workdirError, setWorkdirError] = useState<string>()

  useLayoutEffect(() => {
    active.current = true
    useToasts.getState().dismiss("project:save")
    return () => { active.current = false }
  }, [])

  const submit = async (decision?: ProjectPatch["instruction_decision"]) => {
    setSaving(true)
    setWorkdirError(undefined)
    useToasts.getState().dismiss("project:save")
    try {
      const patch: ProjectPatch = {}
      if (!project || name !== project.name) patch.name = name.trim()
      if (!project || workdir !== project.workdir) patch.workdir = workdir
      if (!project || memory !== project.memory_enabled) patch.memory_enabled = memory
      if (!project || prompt !== project.system_prompt) patch.system_prompt = prompt
      if (project?.instruction_revision !== undefined && patch.system_prompt !== undefined) patch.instruction_revision = project.instruction_revision
      const saved = await onSave(decision ? { instruction_decision: decision } : patch)
      if (active.current && !project && onCreated) await onCreated(saved.id)
      if (active.current) onOpenChange(false)
    } catch (e) {
      if (!active.current) return
      // A refused working directory is shown under the field that caused it.
      if (e instanceof ApiError && e.code === "workdir") {
        setWorkdirError(e.message)
      } else {
        toastError(e instanceof ApiError && e.code === "instruction_conflict" ? t("instructions.conflict") : errorMessage(e), {
          id: "project:save",
          title: t("project.saveFailed"),
        })
      }
    } finally {
      if (active.current) setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] max-w-xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{project ? t("project.edit") : t("project.new")}</DialogTitle>
          <DialogDescription>
            {t("project.desc")}
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4">
          <div className="grid gap-1.5">
            <Label htmlFor="project-name">{t("project.name")}</Label>
            <Input
              id="project-name"
              disabled={saving}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="project-prompt">{t("project.instruction")}</Label>
            <Textarea
              id="project-prompt"
              disabled={saving}
              rows={4}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">
              {t("project.instructionHint")}
            </p>
            {project && <InstructionReview project={project} t={t} disabled={saving || choosingWorkdir}
              dirty={name !== project.name || prompt !== project.system_prompt || workdir !== project.workdir || memory !== project.memory_enabled}
              load={(index) => api.instructionVersion(project.id, index)} decide={(decision) => void submit(decision)} />}
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="project-workdir">{t("project.workdir")}</Label>
            <WorkdirInput
              key={project?.id ?? "new"}
              value={workdir}
              onChange={(next) => {
                setWorkdir(next)
                setWorkdirError(undefined)
              }}
              error={workdirError}
              disabled={saving}
              active={open}
              onBusyChange={setChoosingWorkdir}
            />
          </div>

          <div className="flex items-start justify-between gap-4 rounded-md border border-border p-3">
            <div className="min-w-0">
              <Label htmlFor="project-memory">{t("project.memory")}</Label>
              <p className="mt-1 text-xs text-muted-foreground">
                {memoryAvailable
                  ? t("project.memoryOn")
                  : t("project.memoryOff")}
              </p>
              {project ? (
                <p className="mt-1 break-all text-xs text-muted-foreground">
                  {t("project.storedIn", { path: project.memory_dir })}
                </p>
              ) : null}
            </div>
            <Switch
              id="project-memory"
              checked={memory && memoryAvailable}
              disabled={saving || !memoryAvailable}
              onCheckedChange={setMemory}
            />
          </div>
        </div>

        <DialogFooter>
          <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
            {t("project.cancel")}
          </Button>
          <Button
            type="button"
            disabled={saving || choosingWorkdir || name.trim() === ""}
            onClick={() => void submit()}
          >
            {project ? t("project.save") : t("project.create")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
