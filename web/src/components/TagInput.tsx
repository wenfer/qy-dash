import React, { useState, useRef, KeyboardEvent, ClipboardEvent, CompositionEvent } from 'react';
import { X } from 'lucide-react';

export interface TagInputProps {
  value?: string[] | string;
  onChange: (tags: string[], joined: string) => void;
  placeholder?: string;
  id?: string;
  className?: string;
  disabled?: boolean;
}

/**
 * 将传入的字符串或数组规范化为去重、去除首尾空白的标签数组
 * 仅按逗号、分号、换行符切分，不拆分空格，防止干扰输入法选词及含空格标签
 */
function normalizeTags(raw?: string[] | string): string[] {
  if (!raw) return [];
  if (Array.isArray(raw)) {
    return raw.map((s) => s.trim()).filter(Boolean);
  }
  return raw
    .split(/[,，;；\n\r]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export const TagInput: React.FC<TagInputProps> = ({
  value,
  onChange,
  placeholder = '输入后按回车或逗号生成标签',
  id,
  className = '',
  disabled = false,
}) => {
  const [inputValue, setInputValue] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);
  const isComposingRef = useRef(false);

  const tags = normalizeTags(value);

  const emitChange = (newTags: string[]) => {
    // 防呆去重
    const uniqueTags = Array.from(new Set(newTags.map((t) => t.trim()))).filter(Boolean);
    onChange(uniqueTags, uniqueTags.join(','));
  };

  const addTags = (raw: string) => {
    const parts = raw
      .split(/[,，;；\n\r]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) return;

    const next = [...tags];
    for (const p of parts) {
      if (!next.includes(p)) {
        next.push(p);
      }
    }
    emitChange(next);
    setInputValue('');
  };

  const removeTag = (indexToRemove: number) => {
    if (disabled) return;
    const next = tags.filter((_, idx) => idx !== indexToRemove);
    emitChange(next);
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (disabled) return;

    // 如果处于中文等输入法候选阶段（IME composition），不拦截按键，防止误将拼音状态合并为标签
    if (e.nativeEvent.isComposing || isComposingRef.current || e.keyCode === 229) {
      return;
    }

    // 回车或逗号、分号转为标签（移除空格合并，输入法选词按空格不会被误拦截）
    if (e.key === 'Enter' || e.key === ',' || e.key === '，' || e.key === ';' || e.key === '；') {
      e.preventDefault();
      if (inputValue.trim()) {
        addTags(inputValue);
      }
      return;
    }

    // 输入框为空时按退格键，删除最后一个标签
    if (e.key === 'Backspace' && !inputValue && tags.length > 0) {
      e.preventDefault();
      removeTag(tags.length - 1);
    }
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const val = e.target.value;
    // 如果正在使用输入法输入，暂不触发符号切分
    if (isComposingRef.current) {
      setInputValue(val);
      return;
    }

    // 如果输入的文本包含逗号或分号，立即切分生成标签
    if (/[,，;；\n\r]/.test(val)) {
      addTags(val);
    } else {
      setInputValue(val);
    }
  };

  const handleCompositionStart = () => {
    isComposingRef.current = true;
  };

  const handleCompositionEnd = (e: CompositionEvent<HTMLInputElement>) => {
    isComposingRef.current = false;
    const val = e.currentTarget.value;
    // 输入法上屏后如果带有逗号分号，自动生成标签
    if (/[,，;；\n\r]/.test(val)) {
      addTags(val);
    } else {
      setInputValue(val);
    }
  };

  const handlePaste = (e: ClipboardEvent<HTMLInputElement>) => {
    e.preventDefault();
    const pasted = e.clipboardData.getData('text');
    if (pasted) {
      addTags(pasted);
    }
  };

  const handleBlur = () => {
    // 失焦防呆：用户输入完文字没有敲回车/逗号就离开输入框，自动保留为标签
    if (inputValue.trim()) {
      addTags(inputValue);
    }
  };

  return (
    <div
      onClick={() => inputRef.current?.focus()}
      className={`w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-1.5 flex flex-wrap items-center gap-1.5 min-h-[38px] transition cursor-text focus-within:border-sky-500 focus-within:ring-1 focus-within:ring-sky-500/20 ${disabled ? 'opacity-60 cursor-not-allowed' : ''} ${className}`}
    >
      {tags.map((tag, idx) => (
        <span
          key={`${tag}-${idx}`}
          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 select-none group"
        >
          <span>{tag}</span>
          {!disabled && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                removeTag(idx);
              }}
              className="text-slate-400 hover:text-rose-500 rounded-xs transition cursor-pointer p-0.5"
              title="删除此标签"
            >
              <X size={11} />
            </button>
          )}
        </span>
      ))}

      <input
        ref={inputRef}
        id={id}
        type="text"
        disabled={disabled}
        value={inputValue}
        onChange={handleInputChange}
        onKeyDown={handleKeyDown}
        onCompositionStart={handleCompositionStart}
        onCompositionEnd={handleCompositionEnd}
        onPaste={handlePaste}
        onBlur={handleBlur}
        placeholder={tags.length === 0 ? placeholder : '添加...'}
        className="flex-1 min-w-[120px] bg-transparent outline-none text-xs text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 py-0.5 px-1"
      />

      {tags.length > 0 && !disabled && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            emitChange([]);
          }}
          className="text-2xs text-slate-400 hover:text-rose-500 px-1 py-0.5 transition cursor-pointer ml-auto"
          title="清空全部标签"
        >
          清空
        </button>
      )}
    </div>
  );
};
