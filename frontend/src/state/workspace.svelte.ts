import type { Schemas } from '../api/events'
import type { NewSession } from './draft.svelte'
import type { RuntimeChoice } from './runtimes'
import type { Status } from './status'
import type { Model, ModelChoice, Session } from './types'
import type { SkillSource } from './skills'

/** Sessions a project shows in the navbar. Search finds the others. */
export const NAVBAR_LIMIT = 8

type Now<T> = T | Promise<T>

/** What came of opening a folder: the project, or why it cannot be one. */
export interface FolderAnswer {
  project?: string
  problem?: string
  /** The repository to open instead. */
  repository?: string
}

export interface BranchChoice {
  names: string[]
  /** What new work starts from, if nothing else is chosen. Empty if there are none. */
  byDefault: string
}

/** How a project wants its sandboxes. */
export type SandboxConfig = Omit<Schemas['SandboxConfig'], 'imageArchiveCommand'> & {
  /** Only of a project. */
  imageArchiveCommand?: string
  /** Only of the person: the CLI for sessions on this computer, if they do not say where it is. */
  foundClaudePath?: string
}
export type SandboxSettings = Schemas['SandboxSettings'] &
  Pick<Schemas['SandboxDefaultSettings'], 'hostClaudePath'>

/** What a request refused in the settings, to show beside what was refused. */
export interface SettingProblems {
  /** Why the path of Claude's CLI cannot be used. */
  hostClaudePath?: string
  /** Why a path of skills cannot be used, by its place in the list. */
  skills?: Record<number, string>
  /** The same for a path of agent files. */
  agents?: Record<number, string>
}

export interface Found<S extends Session = Session> {
  session: S
  /** Lines of text from the session, in which the words may be. */
  lines: string[]
}

const byRecency = (a: Session, b: Session) => b.updatedAt - a.updatedAt

/** It is being deleted, and nothing needs to be done about that. */
export const isLeaving = ({ deletion }: Session): boolean =>
  !!deletion && deletion.state !== 'needs_you'

/** Projects and their sessions, as every screen sees them. */
export abstract class Workspace<S extends Session = Session> {
  /** Names of the projects, the most recently used first. No two are the same. */
  abstract readonly projects: string[]
  abstract readonly sessions: S[]
  /** False until the projects and sessions are known. */
  abstract readonly ready: boolean
  /** The models to choose from. */
  abstract readonly models: Model[]
  /** What a new session begins with. */
  abstract readonly choice: ModelChoice
  /** The sample data also has what is not built, such as servers of its own. */
  readonly isSample: boolean = false
  /** Counts the changes of any project's sandbox settings. What was read before is out of date. */
  sandboxChanges = $state(0)

  /** What a message in a new session of the project can ask for. */
  abstract skillsOf(project: string): SkillSource
  abstract status(session: S): Status
  abstract openFolder(path: string): Now<FolderAnswer>
  /** Starts a session with its first message, or says what is wrong. */
  abstract start(project: string, starting: NewSession): Now<S | string>
  /** The branches that a session can start from. */
  abstract branches(project: string): Now<BranchChoice>
  /**
   * Where a new session would work: as the project says, or in the runtime that the person has
   * chosen instead. Nothing if that is not known.
   */
  abstract sandboxConfig(project: string, runtime?: RuntimeChoice): Now<SandboxConfig | undefined>
  /** Why this computer cannot run sandboxes of this kind now. Empty if it can, or if nobody knows. */
  abstract whyUnavailable(runtime: string): Now<string>
  /** Agrees to what the project's settings run. Returns them as they are then, or what is wrong. */
  abstract approveSandboxConfig(project: string, config: SandboxConfig): Now<SandboxConfig | string>
  /**
   * Writes the project's settings, all of them, in place of those that the person has seen.
   * Returns them as they are then, or what is wrong.
   */
  abstract changeSandboxConfig(
    project: string,
    seen: SandboxConfig,
    settings: SandboxSettings
  ): Now<SandboxConfig | SettingProblems | string>
  /** The person's own defaults, for what the projects do not say. They need no approval. */
  abstract sandboxDefaults(): Now<SandboxConfig | undefined>
  /** Writes them, as `changeSandboxConfig` does. */
  abstract changeSandboxDefaults(
    seen: SandboxConfig,
    settings: SandboxSettings
  ): Now<SandboxConfig | SettingProblems | string>
  /** Why a new session cannot have this name, or nothing. */
  abstract nameProblem(name: string, inProject?: boolean): string
  /** Renames, or says what is wrong. */
  abstract rename(session: S, name: string): Now<string>
  /** These say whether it was done. */
  abstract archive(session: S): Now<boolean>
  abstract restore(session: S): Now<boolean>
  /** Begins to delete a session. With the signal it is given up, unless it has begun. */
  abstract remove(session: S, signal?: AbortSignal): Now<boolean>
  /** Finds sessions that have every word. Matching names come first, then the newest. */
  abstract search(text: string, project: string, signal: AbortSignal): Now<Found<S>[]>
  /** What to show of a session that was not searched for. */
  abstract lines(session: S): string[]

  find(id: string): S | undefined {
    return this.sessions.find((session) => session.id === id)
  }

  /** The other session in the project that already uses a name. */
  named(project: string, name: string, self?: S): S | undefined {
    const wanted = name.toLowerCase()
    return this.sessions.find(
      (session) =>
        session.id !== self?.id &&
        session.project === project &&
        this.namesOf(session).some((used) => used.toLowerCase() === wanted)
    )
  }

  /** Why a session cannot be renamed to this, or nothing. */
  renameProblem(session: S, name: string): string {
    if (!name) return 'Enter a name'
    return this.named(session.project, name, session) ? 'Already in use' : ''
  }

  /** The project's sessions, the most recent first, without those archived or being deleted. */
  recent(project?: string): S[] {
    return this.sessions
      .filter(
        (session) =>
          !session.archived && !session.deletion && (!project || session.project === project)
      )
      .sort(byRecency)
  }

  /** What the navbar shows of a project, and what it leaves to search. */
  listed(project: string, current?: Session): { shown: S[]; older: S[] } {
    // An archived one that cannot be deleted needs a place to say so.
    const deleted = this.sessions.filter(
      (session) =>
        session.deletion &&
        session.project === project &&
        (!session.archived || !isLeaving(session))
    )
    const all = [...this.recent(project), ...deleted].sort(byRecency)
    // One that waits for the person, or runs, is never hidden. Nor is one that search leaves out.
    const isPressing = (session: S) =>
      !!session.deletion || ['needs', 'working'].includes(this.status(session).mark!)
    const stays = (session: S, index: number) =>
      index < NAVBAR_LIMIT || isPressing(session) || session.id === current?.id
    const shown = all.filter(stays)
    const open = current?.archived ? this.find(current.id) : undefined
    if (open?.project === project && !shown.includes(open)) shown.push(open)
    return { shown, older: all.filter((session, index) => !stays(session, index)) }
  }

  /** Where to go when a session is gone: the same project if it has one, else the most recent. */
  after(session: Session): S | undefined {
    const rest = (project?: string) => this.recent(project).filter(({ id }) => id !== session.id)
    return rest(session.project)[0] ?? rest()[0]
  }

  protected namesOf(session: S): string[] {
    return [session.name]
  }
}
