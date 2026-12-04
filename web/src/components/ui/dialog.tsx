import * as React from 'react';
import * as Primitive from '@radix-ui/react-dialog';
import { X } from 'lucide-react';
import { cn } from '@/lib/utils';
import { Button } from './button';

export const Dialog = Primitive.Root;
export const DialogTrigger = Primitive.Trigger;
export const DialogPortal = Primitive.Portal;
export const DialogClose = Primitive.Close;

export const DialogOverlay = React.forwardRef<
  React.ElementRef<typeof Primitive.Overlay>,
  React.ComponentPropsWithoutRef<typeof Primitive.Overlay>
>(({ className, ...props }, ref) => (
  <Primitive.Overlay ref={ref} className={cn('ui-dialog-overlay', className)} {...props} />
));
DialogOverlay.displayName = 'DialogOverlay';

export const DialogContent = React.forwardRef<
  React.ElementRef<typeof Primitive.Content>,
  React.ComponentPropsWithoutRef<typeof Primitive.Content> & { closeLabel?: string; hideClose?: boolean }
>(({ className, children, closeLabel = '关闭对话框', hideClose = false, ...props }, ref) => (
  <DialogPortal>
    <DialogOverlay />
    <Primitive.Content ref={ref} className={cn('ui-dialog-content ann-modal-content', className)} {...props}>
      {children}
      {!hideClose && (
        <DialogClose asChild>
          <Button type="button" variant="ghost" size="icon" aria-label={closeLabel} className="ann-modal-close">
            <X size={16} aria-hidden="true" />
          </Button>
        </DialogClose>
      )}
    </Primitive.Content>
  </DialogPortal>
));
DialogContent.displayName = 'DialogContent';

export const DialogHeader = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cn('ui-dialog-header', className)} {...props} />
);

export const DialogFooter = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cn('ui-dialog-footer', className)} {...props} />
);

export const DialogTitle = React.forwardRef<
  React.ElementRef<typeof Primitive.Title>,
  React.ComponentPropsWithoutRef<typeof Primitive.Title>
>(({ className, ...props }, ref) => (
  <Primitive.Title ref={ref} className={cn('ui-dialog-title', className)} {...props} />
));
DialogTitle.displayName = 'DialogTitle';

export const DialogDescription = React.forwardRef<
  React.ElementRef<typeof Primitive.Description>,
  React.ComponentPropsWithoutRef<typeof Primitive.Description>
>(({ className, ...props }, ref) => (
  <Primitive.Description ref={ref} className={cn('ui-dialog-description', className)} {...props} />
));
DialogDescription.displayName = 'DialogDescription';
