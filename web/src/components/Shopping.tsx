import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Archive, ArchiveRestore, ArrowLeftRight, Check, ChevronDown, Circle, CircleCheck, ClipboardList, House, Pencil, Plus, Star, Trash2, Undo2, X } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import { useSession } from './Session';
import { snapshot } from '../lib/snapshots';
import { commit, localHomes, removePurchase, queuePurchases, type Home, type Item } from '../lib/outbox';
import { listError, purchaseTime, splitShoppingList } from '../lib/shopping';
import { useShoppingEvents } from '../lib/useShoppingEvents';
import { Dialog } from './Dialog';
import './shopping.css';

type Props = { familyId: number; userId: number; timezone?: string };
type Category = { id: number; name: string };
type Change = { remove: Item; home: number }
  | { path: string; method: 'PUT' | 'POST'; data?: object }
  | { home: number; item?: Item; input: Pick<Item, 'title' | 'categoryId' | 'planned' | 'boughtAt'> };

export function homesQuery(user: number, family?: number, all = false) {
  return snapshot<{ homes: Home[]; categories: Category[]; fullHistory?: boolean }>(['homes', user, family],
    '/api/families/' + family + '/homes?categories=1&bought=' + (all ? 'all' : 'recent'));
}

function useHomes({ familyId, userId, timezone }: Props) {
  const client = useQueryClient();
  const { user, changes, offline } = useSession();
  const base = '/api/families/' + familyId + '/homes';
  const [all, setAll] = useState(false);
  const query = useQuery({
    ...homesQuery(userId, familyId, all),
    refetchInterval: 10000, refetchOnMount: 'always',
  });
  const { refetch } = query;
  useEffect(() => { if (all) void refetch(); }, [all, refetch]);
  const change = useMutation({
    networkMode: 'always',
    mutationFn: async (action: Change) => {
      if ('remove' in action) return removePurchase(userId, familyId, action.home, action.remove);
      if ('home' in action) {
        const { item, home, input } = action;
        return commit(client, userId, {
          kind: 'homes', family: familyId, id: item?.id ?? 0, version: item?.version ?? 1,
          title: input.title, home, input, base: item, timezone,
        }, offline);
      }
      const { method, path, data } = action;
      await api(base + path, { ...(data ? jsonOptions(method, data) : { method }),
        headers: { 'X-Scheduler-User': String(userId) } });
      await client.invalidateQueries({ queryKey: ['homes', userId, familyId] });
    },
  });
  const feedback = <>
    {query.isLoading && <p role="status">Загружаем дома…</p>}
    {offline && !query.data && <p>Покупки ещё не загружены на это устройство.</p>}
    {!offline && query.isError && <button className="text-button" onClick={() => query.refetch()}>Не удалось обновить список. Повторить</button>}
    {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
  </>;
  const history = {
    full: query.data?.fullHistory === true,
    loading: all && query.isFetching,
    load: () => { if (all) void refetch(); else setAll(true); },
  };
  return { homes: localHomes(query.data?.homes ?? [], changes, familyId, user, query.dataUpdatedAt), categories: query.data?.categories ?? [], change, feedback, history };
}

export function HomeSettings(props: Props) {
  const { homes, change, feedback } = useHomes(props);
  const [editing, setEditing] = useState<number>();
  const [name, setName] = useState('');
  const edit = (home?: Home) => {
    setEditing(home?.id);
    setName(home?.name ?? '');
    change.reset();
  };
  return <section className="house-settings">
    <h3>Дома семьи</h3>
    <p>Покупки из Telegram без указания дома попадут в основной дом. Например, «Надо купить молоко».</p>
    {homes.map(home => <div key={home.id} className="house-row">
      <span>{home.name}<small>{home.main ? 'Основной' : home.archived ? 'В архиве' : ''}</small></span>
      <button className="icon-button" disabled={change.isPending} title={'Переименовать ' + home.name} onClick={() => edit(home)}><Pencil size={18}/></button>
      {!home.main && !home.archived && <button className="icon-button" disabled={change.isPending}
        title={'Сделать основным ' + home.name} onClick={() => change.mutate({ method: 'PUT', path: '/' + home.id + '/main' })}><Star size={19}/></button>}
      {!home.main && <button className="icon-button" disabled={change.isPending}
        title={(home.archived ? 'Вернуть из архива ' : 'В архив ') + home.name}
        onClick={() => change.mutate({ method: 'PUT', path: '/' + home.id, data: { name: home.name, archived: !home.archived } }, { onSuccess: () => edit() })}>
        {home.archived ? <ArchiveRestore size={18}/> : <Archive size={18}/>}</button>}
    </div>)}
    {homes.length > 1 && <small>Звезда выбирает основной дом для всей семьи. Архив скрывает дом вместе с его списками.</small>}
    <form className="house-form" onSubmit={event => {
      event.preventDefault();
      if (!name.trim() || change.isPending) return;
      change.mutate({ method: editing ? 'PUT' : 'POST', path: editing ? '/' + editing : '',
        data: { name, archived: homes.find(h => h.id === editing)?.archived ?? false } }, { onSuccess: () => edit() });
    }}>
      <input aria-label="Название дома" placeholder="Название дома" maxLength={60} required disabled={change.isPending}
        value={name} onChange={event => setName(event.target.value)} />
      <button className="secondary-button" disabled={!name.trim() || change.isPending}>{editing ? 'Сохранить дом' : 'Добавить дом'}</button>
      {editing && <button type="button" className="icon-button" onClick={() => edit()} title="Отмена"><X/></button>}
    </form>
    {feedback}
  </section>;
}

// Built-in lists have no category ID in storage.
const immediate = 0;
const later = -1;
const builtIn = [{ id: immediate, name: 'Ближайшие' }, { id: later, name: 'Запланированные' }];
const listOf = (item: Item) => item.planned ? later : item.categoryId;
const destination = (id: number) => ({ planned: id === later, categoryId: Math.max(0, id) });

export function Shopping(props: Props & { timezone: string }) {
  const { offline } = useSession();
  const { homes, categories, change, feedback, history } = useHomes(props);
  useShoppingEvents(props.userId, props.familyId, offline);
  const client = useQueryClient();
  const [selected, setSelected] = useState(immediate);
  const [last, setLast] = useState<number>();
  useEffect(() => {
    if (last == null) return;
    const timer = window.setTimeout(() => setLast(undefined), 6500);
    return () => window.clearTimeout(timer);
  }, [last]);
  const [editor, setEditor] = useState<Category>();
  const lists = [...builtIn, ...categories];
  const current = lists.find(c => c.id === selected) ?? builtIn[0];
  const active = homes.filter(home => !home.archived);
  const count = (id: number) => active.reduce((n, h) => n + h.items.filter(i => listOf(i) === id).length, 0);
  const save = useMutation({
    mutationFn: ({ id, name, remove }: Category & { remove?: boolean }) => {
      const url = '/api/families/' + props.familyId + '/shopping-categories' + (id ? '/' + id : '');
      return api<Category>(url, remove ? { method: 'DELETE' } : jsonOptions(id ? 'PUT' : 'POST', { name }));
    },
    onSuccess: async (result, input) => {
      await client.invalidateQueries({ queryKey: ['homes', props.userId, props.familyId] });
      setSelected(input.remove ? immediate : result.id);
      setEditor(undefined);
    },
  });
  const open = (category: Category) => { save.reset(); setEditor(category); };
  return <main className="shopping-board">
    {feedback}
    <div className="shop-tabs">
      {lists.map(list => <button key={list.id} aria-pressed={current.id === list.id} disabled={change.isPending}
        onClick={() => { setLast(undefined); setSelected(list.id); }}>{list.name} <b>{count(list.id)}</b></button>)}
    </div>
    {!offline && <div className="category-tools">
      <button className="text-button" disabled={change.isPending} onClick={() => open({ id: 0, name: '' })}><Plus size={17}/>Категория</button>
      {current.id > 0 && <button className="text-button" disabled={change.isPending} onClick={() => open(current)}><Pencil size={15}/>Изменить категорию</button>}
    </div>}
    {editor && <Dialog title={editor.id ? 'Изменить категорию' : 'Новая категория'} onClose={() => !save.isPending && setEditor(undefined)}>
      <form className="entry-form" onSubmit={event => {
        event.preventDefault();
        if (editor.name.trim() && !save.isPending) save.mutate(editor);
      }}>
        <label>Название категории<input autoFocus maxLength={48} required placeholder="Например, Новый год"
          value={editor.name} onChange={event => setEditor({ ...editor, name: event.target.value })}/></label>
        <small>Категория будет доступна всей семье во всех домах.</small>
        {save.error && <p className="form-error" role="alert">{save.error.message}</p>}
        <button className="primary-button" disabled={save.isPending || !editor.name.trim()}>{editor.id ? 'Сохранить категорию' : 'Создать категорию'}</button>
        {editor.id > 0 && <button className="danger-button" type="button" disabled={save.isPending}
          onClick={() => { if (window.confirm('Удалить пустую категорию во всех домах? Купленные товары останутся в истории «Ближайших».')) save.mutate({ ...editor, remove: true }); }}>Удалить категорию</button>}
      </form>
    </Dialog>}
    {active.map(home => <HomeList key={home.id + ':' + current.id} home={home} selected={current.id} lists={lists}
      change={change} history={history} family={props.familyId} timezone={props.timezone} last={last} setLast={setLast} />)}
  </main>;
}

function HomeList({ home, selected, lists, change, history, family, timezone, last, setLast }: {
  home: Home;
  selected: number;
  lists: Category[];
  change: ReturnType<typeof useHomes>['change'];
  history: ReturnType<typeof useHomes>['history'];
  family: number;
  timezone: string;
  last?: number;
  setLast: (id?: number) => void;
}) {
  const { offline, changes, user } = useSession();
  const syncing = (item: Item) => changes.some(op => op.kind === 'homes' && op.family === family &&
    op.home === home.id && op.id === item.id && (op.error || !offline || op.attempted));
  const planned = selected === later;
  const items = home.items.filter(item => listOf(item) === selected);
  const bought = (home.bought ?? []).filter(item => listOf(item) === selected);
  const [expanded, setExpanded] = useState(true);
  const [visible, setVisible] = useState(5);
  const [paste, setPaste] = useState<string>();
  const latest = bought.find(i => i.id === last && i.buyer === user.username);
  function toggle(item: Item) {
    const boughtAt = item.boughtAt ? undefined : new Date().toISOString();
    change.mutate({ home: home.id, item, input: { title: item.title, ...destination(selected), boughtAt } }, {
      onSuccess: () => {
        setLast(boughtAt ? item.id : undefined);
        if (boughtAt) setExpanded(true);
      },
    });
  }
  const [moving, setMoving] = useState<Item>();
  const transfer = (item: Item, id: number) => change.mutate({
    home: home.id, item, input: { title: item.title, ...destination(id) },
  }, { onSuccess: () => setMoving(undefined) });
  const [editing, setEditing] = useState<Item>();
  const field = useRef<HTMLInputElement>(null);
  const [title, setTitle] = useState('');
  const reset = () => { setEditing(undefined); setTitle(''); };
  const remove = (item: Item) => change.mutate({ home: home.id, remove: item }, { onSuccess: editing ? reset : undefined });
  const [confirmClear, setConfirmClear] = useState(false);
  useEffect(() => { if (!bought.length) setConfirmClear(false); }, [bought.length]);
  const waiting = changes.some(op => op.kind === 'homes' && op.family === family && op.home === home.id &&
    (op.input?.boughtAt || op.base?.boughtAt || (!op.input && !op.removal)));
  const cannotClear = offline || waiting || change.isPending;
  const submit = () => {
    if (!title.trim() || change.isPending || (editing && syncing(editing))) return;
    change.mutate({ home: home.id, item: editing, input: { title: title.trim(), ...destination(selected) } }, { onSuccess: reset });
  };
  return <section className="home-list" aria-label={home.name}>
    <div className="shop-head">
      <h2 className="shop-house"><House size={21}/>{home.name}{home.main && <small>Основной</small>}</h2>
      <button className="shop-paste" disabled={change.isPending || !!editing} onClick={() => { setLast(undefined); setPaste(''); }}>
        <ClipboardList size={18}/>Вставить список
      </button>
    </div>
    <form className="shop-add" onSubmit={event => { event.preventDefault(); submit(); }}>
      <input ref={field} aria-label="Название покупки" maxLength={160} required autoComplete="off" readOnly={change.isPending}
        onPaste={e => {
          if (editing || change.isPending) return;
          const text = e.clipboardData.getData('text');
          if (splitShoppingList(text).length > 1) { e.preventDefault(); setLast(undefined); setPaste(text); }
        }}
        placeholder={editing ? 'Изменить покупку' : planned ? 'Например, диван' : 'Что купить?'} value={title} onChange={event => setTitle(event.target.value)}/>
      <button className="primary-button" disabled={change.isPending || !title.trim() || (editing && syncing(editing))} aria-label={editing ? 'Сохранить покупку' : 'Добавить покупку'}>
        {editing ? <Check/> : <Plus/>}<span>{editing ? 'Сохранить' : 'Добавить'}</span>
      </button>
      {editing && <button type="button" className="icon-button" title="Отмена" onClick={reset}><X/></button>}
    </form>
    {editing && <button className="text-button shop-danger" disabled={change.isPending || syncing(editing)}
      onClick={() => remove(editing)}><Trash2 size={17}/>Удалить позицию</button>}
    {items.map(item => {
      const move = lists.length > 2 ? 'Перенести' : planned ? 'В ближайшие' : 'В запланированные';
      return <ActiveRow key={item.id} title={item.title} disabled={change.isPending || syncing(item) || !!editing}
        remove={() => remove(item)}>
        <button className="icon-button buy" disabled={change.isPending || syncing(item) || !!editing} aria-label={'Куплено ' + item.title} title="Отметить купленным"
          onClick={() => toggle(item)}><Circle size={23}/></button>
        <span>{item.title}<small>{item.author}{syncing(item) && ' · Синхронизация…'}</small></span>
        <button className="icon-button" title={'Изменить ' + item.title} disabled={change.isPending || syncing(item)}
          onClick={() => { setEditing(item); setTitle(item.title); field.current?.focus(); }}><Pencil size={17}/></button>
        <button className="icon-button" title={move + ' · ' + item.title} disabled={change.isPending || syncing(item) || !!editing}
          onClick={() => { if (lists.length > 2) { change.reset(); setMoving(item); } else transfer(item, planned ? immediate : later); }}><ArrowLeftRight size={19}/></button>
      </ActiveRow>;
    })}
    {moving && <Dialog title="Перенести покупку" onClose={() => setMoving(undefined)}>
      <div className="entry-form">
        <strong>{moving.title} · {home.name}</strong>
        {lists.filter(c => c.id !== selected).map(c => <button key={c.id} className="secondary-button" disabled={change.isPending || syncing(moving)}
          onClick={() => transfer(moving, c.id)}>{c.name}</button>)}
        {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
      </div>
    </Dialog>}
    {!items.length && <small className="shop-empty">{bought.length ? 'Всё куплено' : planned ? 'Пока ничего не запланировано' : 'Список пока пуст'}</small>}
    {latest && <div className="shop-undo" role="status">
      <span>Куплено · {latest.title}</span>
      <button disabled={change.isPending || syncing(latest)} onClick={() => toggle(latest)}>Отменить</button>
    </div>}
    {bought.length > 0 && <div className="shop-history">
      <button className="history-toggle" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
        <ChevronDown size={18}/>Куплено <b>{!history.full && bought.length > 50 ? '50+' : bought.length}</b>
      </button>
      {expanded && <>
        {bought.slice(0, visible).map(item => <div className="shop-row purchased" key={item.id}>
          <CircleCheck size={22} aria-hidden="true"/>
          <span><s>{item.title}</s><small>{item.buyer} · <time dateTime={item.boughtAt}>{purchaseTime(item.boughtAt!, timezone)}</time></small></span>
          <button className="restore-buy" aria-label={'Вернуть ' + item.title} disabled={change.isPending || syncing(item)} onClick={() => toggle(item)}>
            <Undo2 size={18}/>Вернуть
          </button>
        </div>)}
        {visible < bought.length && <button className="text-button" onClick={() => setVisible(visible + 10)}>Показать ещё</button>}
        {visible >= bought.length && !history.full && bought.length > 50 &&
          <button className="text-button" disabled={offline || history.loading} onClick={history.load}>
            {offline ? 'Ранние покупки доступны с интернетом' : 'Загрузить всю историю'}
          </button>}
        <div className="history-tools">
          <small>{offline ? 'Очистка доступна с интернетом' : waiting ? 'Дождитесь синхронизации покупок' : 'Храним покупки 90 дней'}</small>
          <button className="text-button shop-danger" disabled={cannotClear}
            onClick={() => { change.reset(); setConfirmClear(true); }}><Trash2 size={16}/>Очистить историю</button>
        </div>
      </>}
      {confirmClear && <Dialog title="Очистить историю?" onClose={() => setConfirmClear(false)}>
        <div className="entry-form">
          <strong>{home.name} · {lists.find(list => list.id === selected)?.name}</strong>
          <span>Все купленные товары из этого списка исчезнут у всей семьи, включая те, что ещё не загружены. Отменить очистку нельзя.</span>
          <span>Товары, которые ещё нужно купить, останутся в списке.</span>
          {(offline || waiting) && <small>Для очистки подключитесь к сети и дождитесь синхронизации.</small>}
          {change.error && <p className="form-error" role="alert">{change.error.message}</p>}
          <button className="secondary-button" disabled={change.isPending} onClick={() => setConfirmClear(false)}>Отмена</button>
          <button className="danger-button" disabled={cannotClear} onClick={() => {
            change.mutate({ method: 'POST', path: '/' + home.id + '/history/clear', data: destination(selected) },
              { onSuccess: () => { setConfirmClear(false); setVisible(5); setLast(undefined); } });
          }}>Удалить историю списка</button>
        </div>
      </Dialog>}
    </div>}
    {paste !== undefined && <PasteList family={family} home={home} list={lists.find(c => c.id === selected)!}
      initial={paste} close={() => setPaste(undefined)} />}
  </section>;
}

function ActiveRow({ title, disabled, remove, children }: {
  title: string; disabled: boolean; remove: () => void; children: ReactNode;
}) {
  const start = useRef<{ clientX: number; clientY: number } | null>(null);
  const [revealed, setRevealed] = useState(false);
  return <div className="shop-row active-row" data-revealed={revealed}
    onTouchStart={event => { start.current = event.touches.length === 1 ? event.touches[0] : null; }}
    onTouchCancel={() => { start.current = null; }}
    onTouchEnd={event => {
      const first = start.current;
      start.current = null;
      if (!first || disabled) return;
      const end = event.changedTouches[0];
      const dx = end.clientX - first.clientX;
      if (Math.abs(dx) >= 44 && Math.abs(dx) > 2 * Math.abs(end.clientY - first.clientY)) setRevealed(dx < 0);
    }}>
    {children}
    <button className="icon-button row-delete" aria-label={'Удалить ' + title} title={'Удалить ' + title}
      disabled={disabled} onClick={remove}><Trash2 size={18}/></button>
  </div>;
}

function PasteList({ family, home, list, initial, close }: {
  family: number; home: Home; list: Category; initial: string; close: () => void;
}) {
  const { user, offline, sync } = useSession();
  const [text, setText] = useState(initial);
  const titles = splitShoppingList(text);
  const error = listError(titles);
  const add = useMutation({
    networkMode: 'always',
    mutationFn: () => queuePurchases(user.id, family, home.id, titles.map(title => ({ title, ...destination(list.id) }))),
    onSuccess: () => { close(); if (!offline) void sync(); },
  });
  return <Dialog title="Вставить список" onClose={() => !add.isPending && close()}>
    <form className="entry-form paste-form" onSubmit={event => {
      event.preventDefault();
      if (titles.length && !error && !add.isPending) add.mutate();
    }}>
      <strong>{home.name} · {list.name}</strong>
      <label>Список покупок
        <textarea autoFocus rows={5} value={text} readOnly={add.isPending} onChange={event => setText(event.target.value)}
          placeholder={'Морковь, картофель\nФарш говяжий\nМолоко 1,5 л'}/>
      </label>
      <small>До 20 позиций. Разделяйте запятыми или переносами строк.</small>
      {!error && titles.length > 0 && <ol>{titles.map((title,i) => <li key={i}>{title}</li>)}</ol>}
      {(error || add.error) && <p className="form-error" role="alert">{error ?? add.error?.message}</p>}
      <button className="primary-button" disabled={!titles.length || !!error || add.isPending}>
        Добавить в список{titles.length ? ' · ' + titles.length : ''}
      </button>
    </form>
  </Dialog>;
}
