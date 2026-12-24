package main

import (
	"fmt"
	"strings"

	"github.com/oiweiwei/midl-gen-go/ndrbin"
	"github.com/spf13/cobra"
)

// newNDRCheckCmd is the command that reads the NDR compiled into Windows binaries.
func newNDRCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ndrcheck",
		Short: "read the NDR format strings compiled into Windows binaries",
		Long: `ndrcheck reads what MIDL compiled into a Windows binary (a server, or a proxy/stub DLL) and describes the wire
shape of the operations. Windows ships no IDL: the compiled format strings are the ground truth the IDL files and
the generated code are compared to.`,
	}
	cmd.AddCommand(newNDRDumpCmd())
	return cmd
}

func newNDRDumpCmd() *cobra.Command {
	var uuidFilter string
	var ops int
	cmd := &cobra.Command{
		Use:   "dump <binary>...",
		Short: "list the RPC server interfaces of the binaries and the wire type of every parameter",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			for _, path := range args {
				img, err := ndrbin.Open(path)
				if err != nil {
					return err
				}
				ifaces := ndrbin.FindInterfaces(img)
				fmt.Fprintf(out, "%s: %d server interface(s)\n", path, len(ifaces))
				for _, i := range ifaces {
					if uuidFilter != "" && !strings.EqualFold(i.ID.String(), uuidFilter) {
						continue
					}
					fmt.Fprintf(out, "\n%s\n", i.Describe())
					for op := 0; op < ops; op++ {
						p, err := i.Proc(op)
						if err != nil {
							fmt.Fprintf(out, "  op %d: %v\n", op, err)
							break
						}
						fmt.Fprintf(out, "  op %d (stack %d)%s\n", op, p.StackSize, map[bool]string{true: " [object]"}[p.Object])
						for k, prm := range p.Params {
							fmt.Fprintf(out, "    %d %s %s\n", k, prm.Dir(), prm.Type.Text())
						}
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&uuidFilter, "uuid", "", "only the interface with this UUID")
	cmd.Flags().IntVar(&ops, "ops", 8, "number of operations to decode per interface")
	return cmd
}
